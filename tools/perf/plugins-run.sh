#!/usr/bin/env bash
# Q2: one load run of tools/perf/k6-plugins.js against the plugin load-test server (tools/perf/plugins-lt.sh) and the
# DB metrics around it. Usage: tools/perf/plugins-run.sh <label>  (env: OUT dir with tokens.env, PGC container, DB,
# BASE, OPS, RATE, DUR). Prints one line: label, total/plugin connections (max), pool waits, p95 per api, RPS, errors,
# DB CPU seconds/s, WAL MB/s, core.rate_limits writes.
set -euo pipefail
L=${1:-run}; OUT=${OUT:?}; PGC=${PGC:-q2-pg}; DB=${DB:-webkit_perf_q2}; BASE=${BASE:-http://localhost:28680}; OPS=${OPS:-http://localhost:29690}
R=$(cd "$(dirname "$0")/../.." && pwd)
. "$R/tools/perf/guard.sh"; perf_guard_db "$DB"   # PRF-07: before any psql or load
set -a; . $OUT/tokens.env; set +a
q() { docker exec $PGC psql -U webkit -d $DB -tAc "$1"; }
cpu() { docker exec $PGC sh -c 'grep usage_usec /sys/fs/cgroup/cpu.stat | cut -d" " -f2'; }
waits() { curl -s $OPS/metrics | awk '/^webkit_db_pool_wait_count_total\{plugin=""\}/ {c+=$2} /^webkit_db_pool_wait_count_total\{plugin="[a-z]/ {p+=$2} END {print c+0 "," p+0}'; }
rl() { q "SELECT coalesce(n_tup_ins + n_tup_upd, 0) FROM pg_stat_user_tables WHERE schemaname = 'core' AND relname = 'rate_limits'"; }
q "SELECT pg_stat_statements_reset()" >/dev/null 2>&1 || true
lsn0=$(q "SELECT pg_current_wal_lsn()"); cpu0=$(cpu); w0=$(waits); rl0=$(rl); t0=$(date +%s.%N)
( while :; do q "SELECT count(*) || ' ' || count(*) FILTER (WHERE usename LIKE 'webkit_plugin_%') FROM pg_stat_activity WHERE datname = '$DB'"; sleep 1; done ) > $OUT/conns-$L.txt 2>/dev/null &
SP=$!
docker run --rm --user "$(id -u):$(id -g)" --network host -v "$R/tools/perf":/s -v "$OUT":/o -e BASE -e TOKEN_ADMIN \
  -e RATE=${RATE:-400} -e DUR=${DUR:-60} grafana/k6:0.54.0 run --quiet --summary-export=/o/k6-$L.json /s/k6-plugins.js > $OUT/k6-$L.log 2>&1 || true
kill $SP 2>/dev/null || true; sleep 2   # let the bulk-read batcher flush
t1=$(date +%s.%N); lsn1=$(q "SELECT pg_current_wal_lsn()"); cpu1=$(cpu); w1=$(waits); rl1=$(rl)
wal=$(q "SELECT pg_wal_lsn_diff('$lsn1', '$lsn0')")
python3 - "$OUT/k6-$L.json" "$L" "$OUT/conns-$L.txt" "$t0" "$t1" "$cpu0" "$cpu1" "$wal" "$w0" "$w1" "$rl0" "$rl1" <<'PY'
import json, sys
f, L, cf, t0, t1, c0, c1, wal, w0, w1, r0, r1 = sys.argv[1:]
m = json.load(open(f))['metrics']; dt = float(t1) - float(t0)
tot = mx = 0
for line in open(cf):
    p = line.split()
    if len(p) == 2: tot, mx = max(tot, int(p[0])), max(mx, int(p[1]))
p95 = lambda a: m.get('http_req_duration{api:%s}' % a, {}).get('p(95)', float('nan'))
reqs = m['http_reqs']['count']; rate = m['http_reqs']['rate']; err = 100 * m['http_req_failed']['value']
cpu = (int(c1) - int(c0)) / 1e6
wc = [int(float(b) - float(a)) for a, b in zip(w0.split(','), w1.split(','))]
print(f"{L}: conns max {tot} (plugin roles {mx}) | pool waits core {wc[0]} plugins {wc[1]} | p95 ms core_read {p95('core_read'):.1f} core_write {p95('core_write'):.1f} "
      f"plugin_read {p95('plugin_read'):.1f} plugin_write {p95('plugin_write'):.1f} | {rate:.0f} req/s ({reqs}) err {err:.2f}% | "
      f"DB CPU {cpu / dt:.2f} s/s, {1000 * cpu / reqs:.2f} ms/req | WAL {int(float(wal)) / 1e6 / dt:.2f} MB/s, {int(float(wal)) / 1024 / reqs:.2f} KB/req | "
      f"rate_limits writes {int(r1) - int(r0)}")
PY
