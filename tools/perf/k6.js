// Light load test (G6). Run through tools/perf/run.sh (docker grafana/k6 pinned). Env: BASE, TOKEN_ADMIN, TOKEN_SCOPED,
// LOGIN_EMAIL, LOGIN_PASSWORD, DUR (per scenario, default 20s), VUS (default 10).
// Scenarios run one after another (startTime offsets) so each gets the whole box: login, users list (filter + keyset),
// resources list (filter + keyset, admin and scope-restricted), search, write (POST resource), user_get (P5: GET
// /users/{id}, spec 9.2 "read one object" p95 <= 100 ms). soak (P5) is opt-in (ONLY=soak, see soak.sh): a steady
// mixed load (reads, one-object reads, writes) at SOAK_RPS for SOAK_DUR to watch goroutines/RSS for leaks.
import http from 'k6/http';
import { check, sleep } from 'k6';
import exec from 'k6/execution';

const BASE = __ENV.BASE || 'http://localhost:28080';
const DUR = parseInt(__ENV.DUR || '20');
const VUS = parseInt(__ENV.VUS || '10');
const ADMIN = { headers: { Authorization: `Bearer ${__ENV.TOKEN_ADMIN}` } };
const SCOPED = { headers: { Authorization: `Bearer ${__ENV.TOKEN_SCOPED}` } };
const JSONH = { headers: { Authorization: `Bearer ${__ENV.TOKEN_ADMIN}`, 'Content-Type': 'application/json' } };
const SEARCH_TOKENS = Array.from({ length: 25 }, (_, i) => `wk_perfsearch${String(i + 1).padStart(22, '0')}`);
const OWNER = '01900000-0000-7000-8000-00000000f001';

const names = (__ENV.ONLY || 'login,users,resources,resources_scoped,search,write,badtoken,user_get').split(',');
const SOAK_DUR = __ENV.SOAK_DUR || '10m';
const SOAK_RPS = parseInt(__ENV.SOAK_RPS || '100');
const scenario = (n, i) => n === 'soak'
  // constant arrival rate (not VUs) so a slowdown shows as latency/dropped iterations instead of fewer requests
  ? { executor: 'constant-arrival-rate', exec: n, rate: SOAK_RPS, timeUnit: '1s', duration: SOAK_DUR, preAllocatedVUs: 20, maxVUs: 100, startTime: `${i * (DUR + 3)}s`, tags: { api: n } }
  : { executor: 'constant-vus', exec: n, vus: n === 'login' ? 4 : n === 'search' ? 25 : VUS, duration: `${DUR}s`, startTime: `${i * (DUR + 3)}s`, tags: { api: n } };
const p95 = { login: 'p(95)<1000', badtoken: 'p(95)<100', user_get: 'p(95)<100' };
export const options = {
  scenarios: Object.fromEntries(names.map((n, i) => [n, scenario(n, i)])),
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max'],
  thresholds: Object.fromEntries(names.flatMap((n) => [
    [`http_req_duration{api:${n}}`, [p95[n] || 'p(95)<300']],
    [`http_reqs{api:${n}}`, ['count>0']],
    [`http_req_failed{api:${n}}`, [n === 'badtoken' ? 'rate>0.99' : 'rate<0.01']],
  ])),
};

// Walk keyset pages: each iteration fetches page 1, then follows next_page_token for up to `depth` more pages.
function walk(url, params, depth) {
  let tok = '';
  for (let i = 0; i <= depth; i++) {
    const r = http.get(url + (tok ? `&page_token=${encodeURIComponent(tok)}` : ''), params);
    check(r, { '200': (x) => x.status === 200 });
    tok = r.status === 200 ? r.json('next_page_token') : '';
    if (!tok) break;
  }
}

export function login() {
  const r = http.post(`${BASE}/api/v1/auth/sessions`, JSON.stringify({ email: __ENV.LOGIN_EMAIL, password: __ENV.LOGIN_PASSWORD }),
    { headers: { 'Content-Type': 'application/json', Origin: 'http://localhost:8080',
      // auth_ip is 20/min per client IP (spec 7); the server trusts 127.0.0.0/8 as proxy, so vary the forwarded IP.
      'X-Forwarded-For': `10.${exec.vu.idInTest % 250}.${exec.scenario.iterationInTest % 250}.${(exec.scenario.iterationInTest >> 8) % 250 + 1}` } });
  check(r, { 'login 201': (x) => x.status === 201 });
}
// A wrong token ("Bearer undefined" from a client without a token) must be a fast 401 (G6b).
export function badtoken() {
  const r = http.get(`${BASE}/api/v1/users?page_size=5`, { headers: { Authorization: 'Bearer undefined' } });
  check(r, { '401': (x) => x.status === 401 });
}
export function users() {
  const q = ['user12', 'user4', 'an nguyen', 'phuc'][exec.scenario.iterationInTest % 4];
  walk(`${BASE}/api/v1/users?page_size=50&status=active&q=${encodeURIComponent(q)}`, ADMIN, 2);          // search + status filter
  walk(`${BASE}/api/v1/users?page_size=50&order_by=name`, ADMIN, 3);                                      // sort + keyset
  walk(`${BASE}/api/v1/users?page_size=50`, ADMIN, 3);                                                    // default sort + keyset
}
export function resources() {
  walk(`${BASE}/api/v1/resources?page_size=50&kind=server&status=active`, ADMIN, 3);                       // filter + keyset
  walk(`${BASE}/api/v1/resources?page_size=50&order_by=name&include_total=true`, ADMIN, 2);                // sort + total
  walk(`${BASE}/api/v1/resources?page_size=50&expand=owner_user&label=env:prod`, ADMIN, 1);               // label filter + expand
}
export function resources_scoped() {
  walk(`${BASE}/api/v1/resources?page_size=50`, SCOPED, 3);                                               // permission-filtered
}
export function search() {
  const q = ['res-12', 'res-4', 'user7', 'group-1'][exec.scenario.iterationInTest % 4];
  // search is limited to 60/min per actor: each VU uses its own admin token
  const r = http.get(`${BASE}/api/v1/search?q=${q}`, { headers: { Authorization: `Bearer ${SEARCH_TOKENS[exec.vu.idInTest % 25]}` } });
  check(r, { '200': (x) => x.status === 200 });
  sleep(1.05); // 60 requests/min per actor limit (spec 7) -> 25 actors ~ 24 RPS ceiling
}
export function write() {
  const n = `perf-${exec.vu.idInTest}-${exec.scenario.iterationInTest}-${Date.now()}`;
  const r = http.post(`${BASE}/api/v1/resources`, JSON.stringify({ name: n, kind: 'server', owner_user_id: OWNER, labels: { env: 'dev' } }), JSONH);
  check(r, { '201': (x) => x.status === 201 });
}

// Q1: an audited CORE write (POST /groups -> group.created audit event in the same transaction), opt-in with
// ONLY=write_core. Measures the audit chain head under tamper_evidence=hash_chain without the inventory plugin's own
// limits (rate_limit 200/s and a 4-connection pool, which cap POST /resources before the database does).
export function write_core() {
  const n = `q1-${exec.vu.idInTest}-${exec.scenario.iterationInTest}-${Date.now()}`;
  const r = http.post(`${BASE}/api/v1/groups`, JSON.stringify({ name: n }), JSONH);
  check(r, { '201': (x) => x.status === 201 });
}

// setup: ids for user_get/soak (first 1000 users of the seeded 50k, read once with the admin token).
export function setup() {
  const ids = [];
  let tok = '';
  for (let i = 0; i < 5 && (i === 0 || tok); i++) {
    const r = http.get(`${BASE}/api/v1/users?page_size=200${tok ? `&page_token=${encodeURIComponent(tok)}` : ''}`, ADMIN);
    if (r.status !== 200) break;
    for (const u of r.json('items')) ids.push(u.id);
    tok = r.json('next_page_token');
  }
  return { ids };
}
// P5: one-object read (spec 9.2 p95 <= 100 ms): GET /users/{id} with ETag, MFA flag, groups and role bindings.
export function user_get(data) {
  const id = data.ids[(exec.vu.idInTest * 7919 + exec.scenario.iterationInTest) % data.ids.length];
  const r = http.get(`${BASE}/api/v1/users/${id}`, ADMIN);
  check(r, { '200': (x) => x.status === 200 });
}
// P5 soak: 60% one-object reads, 25% list pages, 10% resource list, 5% writes (each write adds an audit event + outbox
// event, so the job/event dispatcher is exercised too).
export function soak(data) {
  const i = exec.scenario.iterationInTest % 20;
  let r;
  if (i < 12) {
    r = http.get(`${BASE}/api/v1/users/${data.ids[exec.scenario.iterationInTest % data.ids.length]}`, ADMIN);
    check(r, { '200': (x) => x.status === 200 });
  } else if (i < 17) {
    r = http.get(`${BASE}/api/v1/users?page_size=50&status=active`, ADMIN);
    check(r, { '200': (x) => x.status === 200 });
  } else if (i < 19) {
    r = http.get(`${BASE}/api/v1/resources?page_size=50&kind=server`, ADMIN);
    check(r, { '200': (x) => x.status === 200 });
  } else {
    r = http.post(`${BASE}/api/v1/resources`, JSON.stringify({ name: `soak-${exec.vu.idInTest}-${exec.scenario.iterationInTest}-${Date.now()}`, kind: 'server', owner_user_id: OWNER }), JSONH);
    check(r, { '201': (x) => x.status === 201 });
  }
}
