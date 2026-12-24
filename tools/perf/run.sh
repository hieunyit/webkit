#!/usr/bin/env bash
# Repeatable light load test (G6): needs the perf env up (tools/perf/setup.sh; server on :28080), docker, pinned k6.
# Usage: tools/perf/run.sh [label]   -> .orch/g6/k6-<label>.json + table (p50/p95/p99/RPS per API) on stdout.
set -euo pipefail
cd "$(dirname "$0")/../.."
. tools/perf/guard.sh
perf_check_load   # PRF-07: no measuring on a busy machine (PERF_ALLOW_LOAD=1 overrides, recorded in env-<label>.txt)
L=${1:-run}; OUT=${PERF_OUT:-.orch/g6}; tools/perf/env-capture.sh "$OUT/env-$L.txt" || true; set -a; . $OUT/tokens.env; set +a
K6_IMG=${K6_IMG:-grafana/k6:0.54.0}
docker run --rm --user "$(id -u):$(id -g)" --network host -v "$PWD/tools/perf":/s -v "$PWD/$OUT":/o \
  -e BASE=${BASE:-http://localhost:28080} -e TOKEN_ADMIN -e TOKEN_SCOPED -e LOGIN_EMAIL -e LOGIN_PASSWORD -e DUR=${DUR:-20} -e VUS=${VUS:-10} -e ONLY=${ONLY:-login,users,resources,resources_scoped,search,write,badtoken,user_get} \
  -e SOAK_DUR=${SOAK_DUR:-10m} -e SOAK_RPS=${SOAK_RPS:-100} \
  $K6_IMG run --quiet --summary-export=/o/k6-$L.json /s/k6.js > $OUT/k6-$L.log 2>&1 || true
tools/perf/env-capture.sh --after "$OUT/env-$L.txt" || true
DUR=${DUR:-20} SOAK_DUR=${SOAK_DUR:-10m} python3 - "$OUT/k6-$L.json" <<'PY'
import json,sys
import os
DUR=float(os.environ.get('DUR','20'))
m=json.load(open(sys.argv[1]))['metrics']
print('%-18s %8s %8s %8s %8s %8s'%('api','RPS','p50','p95','p99','err%'))
def secs(s):
    mult={'h':3600,'m':60,'s':1}
    return float(s[:-1])*mult[s[-1]] if s[-1] in mult else float(s)
for n in ['login','users','resources','resources_scoped','search','write','write_core','badtoken','user_get','soak']:
    d=m.get('http_req_duration{api:%s}'%n); r=m.get('http_reqs{api:%s}'%n); f=m.get('http_req_failed{api:%s}'%n,{})
    if not d: continue
    dur=secs(os.environ.get('SOAK_DUR','10m')) if n=='soak' else DUR
    print('%-18s %8.1f %8.1f %8.1f %8.1f %8.2f'%(n,r['count']/dur,d['med'],d['p(95)'],d['p(99)'],100*f.get('value',0)))
PY
