// Q2 load test: core traffic + 5 synthetic plugins (lt1..lt5, tools/perf/plugins-lt.sh) at a constant arrival rate.
// Env: BASE, TOKEN_ADMIN (needs ltN:read/write), RATE (req/s, default 400), DUR (s, default 60), PLUGINS (default 5).
// Mix per request: core 40% (users list 20, user get 5, resources list 10, resources create 5) and plugins 60%
// (per plugin: list 7, get 3, create 2). Tags: api = core_read | core_write | plugin_read | plugin_write.
import http from 'k6/http';
import { check } from 'k6';
import exec from 'k6/execution';

const BASE = __ENV.BASE || 'http://localhost:28680';
const RATE = parseInt(__ENV.RATE || '400');
const DUR = parseInt(__ENV.DUR || '60');
const NP = parseInt(__ENV.PLUGINS || '5');
const H = { headers: { Authorization: `Bearer ${__ENV.TOKEN_ADMIN}` } };
const JH = { headers: { Authorization: `Bearer ${__ENV.TOKEN_ADMIN}`, 'Content-Type': 'application/json' } };
const OWNER = '01900000-0000-7000-8000-00000000f001';

export const options = {
  scenarios: { mixed: { executor: 'constant-arrival-rate', rate: RATE, timeUnit: '1s', duration: `${DUR}s`, preAllocatedVUs: 100, maxVUs: 600 } },
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max'],
  thresholds: {
    'http_req_duration{api:core_read}': ['p(95)<300'], 'http_req_duration{api:core_write}': ['p(95)<300'],
    'http_req_duration{api:plugin_read}': ['p(95)<300'], 'http_req_duration{api:plugin_write}': ['p(95)<300'],
    http_req_failed: ['rate<0.01'],
  },
};

export function setup() {
  const ids = { users: [], lt: {} };
  const u = http.get(`${BASE}/api/v1/users?page_size=200`, H);
  if (u.status === 200) ids.users = u.json('items').map((x) => x.id);
  for (let i = 1; i <= NP; i++) {
    const r = http.get(`${BASE}/api/v1/lt${i}`, H);
    ids.lt[i] = r.status === 200 ? r.json('items').map((x) => x.id) : [];
  }
  return ids;
}

const ok = (r) => check(r, { '2xx': (x) => x.status >= 200 && x.status < 300 });

export default function (ids) {
  const n = exec.scenario.iterationInTest;
  const x = (n * 7919) % 100; // deterministic spread over the mix
  if (x < 20) return ok(http.get(`${BASE}/api/v1/users?page_size=50&status=active`, { ...H, tags: { api: 'core_read' } }));
  if (x < 25) return ok(http.get(`${BASE}/api/v1/users/${ids.users[n % ids.users.length]}`, { ...H, tags: { api: 'core_read' } }));
  if (x < 35) return ok(http.get(`${BASE}/api/v1/resources?page_size=50&kind=server`, { ...H, tags: { api: 'core_read' } }));
  if (x < 40) return ok(http.post(`${BASE}/api/v1/resources`, JSON.stringify({ name: `q2-${n}-${Date.now()}`, kind: 'server', owner_user_id: OWNER }), { ...JH, tags: { api: 'core_write' } }));
  const p = 1 + ((x - 40) % NP); // plugin
  const y = Math.floor((x - 40) / NP) % 12;
  if (y < 7) return ok(http.get(`${BASE}/api/v1/lt${p}`, { ...H, tags: { api: 'plugin_read' } }));
  if (y < 10) { const l = ids.lt[p]; return ok(http.get(`${BASE}/api/v1/lt${p}/${l[n % l.length]}`, { ...H, tags: { api: 'plugin_read' } })); }
  return ok(http.post(`${BASE}/api/v1/lt${p}`, JSON.stringify({ name: `q2-${n}` }), { ...JH, tags: { api: 'plugin_write' } }));
}
