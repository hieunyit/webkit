#!/usr/bin/env bash
# PRF-10 stage 1 (record only, no latency gate): fresh throwaway DB, start the server, run k6 PERF_RUNS times, write the
# median of the runs to $PERF_OUT/results.json and summary.md. Needs `docker compose up -d --wait db redis`.
# Fails only when the measurement itself is broken (setup, server, or a scenario without data), never on a slow result.
# Usage: tools/perf/ci-run.sh   (from anywhere; same env as setup.sh, plus PERF_RUNS, DUR, ONLY, K6_IMG)
set -euo pipefail
cd "$(dirname "$0")/../.."
export PERF_DB=${PERF_DB:-webkit_perf_ci} PERF_OUT=${PERF_OUT:-perf-out}
export ONLY=${ONLY:-users,user_get,write,login} DUR=${DUR:-60}
RUNS=${PERF_RUNS:-3} OPS_PORT=${PERF_OPS_PORT:-29090}

tools/perf/setup.sh
server_pid=
cleanup() {
  if [[ -n $server_pid ]]; then kill "$server_pid" 2>/dev/null || true; wait "$server_pid" 2>/dev/null || true; fi
  tools/perf/teardown.sh || true
  rm -f "$PERF_OUT/env.sh" "$PERF_OUT/tokens.env"
}
trap cleanup EXIT

(cd "$PERF_OUT" && . ./env.sh && exec ./server serve) > "$PERF_OUT/server.log" 2>&1 &
server_pid=$!
ready=
for _ in $(seq 60); do
  if curl -fsS "http://localhost:$OPS_PORT/readyz" > /dev/null 2>&1; then ready=1; break; fi
  kill -0 "$server_pid" 2>/dev/null || break
  sleep 1
done
if [[ -z $ready ]]; then echo "ci-run: server not ready" >&2; tail -20 "$PERF_OUT/server.log" >&2; exit 1; fi

for i in $(seq "$RUNS"); do tools/perf/run.sh "ci-$i"; done

python3 -I - "$PERF_OUT" "$RUNS" "$DUR" "$ONLY" <<'PY'
import json, statistics, sys
out, runs, dur, only = sys.argv[1], int(sys.argv[2]), float(sys.argv[3]), sys.argv[4].split(',')
rows, missing = {}, []
for api in only:
    samples = []
    for i in range(1, runs + 1):
        try:
            m = json.load(open(f'{out}/k6-ci-{i}.json'))['metrics']
            d, r = m['http_req_duration{api:%s}' % api], m['http_reqs{api:%s}' % api]
            f = m.get('http_req_failed{api:%s}' % api, {})
            samples.append({'rps': r['count'] / dur, 'p50': d['med'], 'p95': d['p(95)'], 'p99': d['p(99)'],
                            'err_pct': 100 * f.get('value', 0)})
            if r['count'] == 0:
                missing.append(f'{api} run {i}')
        except (OSError, KeyError, ValueError):
            missing.append(f'{api} run {i}')
    if samples:
        rows[api] = {'median': {k: statistics.median(s[k] for s in samples) for k in samples[0]}, 'runs': samples}
json.dump({'runs': runs, 'duration_s': dur, 'scenarios': rows}, open(f'{out}/results.json', 'w'), indent=2)
lines = [f'### k6 HTTP (median of {runs} runs, {dur:g}s each, recording only)', '',
         '| API | RPS | p50 ms | p95 ms | p99 ms | err % |', '|---|---:|---:|---:|---:|---:|']
for api, row in rows.items():
    v = row['median']
    lines.append(f"| {api} | {v['rps']:.1f} | {v['p50']:.1f} | {v['p95']:.1f} | {v['p99']:.1f} | {v['err_pct']:.2f} |")
open(f'{out}/summary.md', 'w').write('\n'.join(lines) + '\n')
print('\n'.join(lines))
if missing:
    sys.exit('ci-run: no measurement for: ' + ', '.join(missing))
PY
