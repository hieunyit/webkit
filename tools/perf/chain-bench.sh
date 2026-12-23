#!/usr/bin/env bash
# Q1: audited-write throughput with audit.tamper_evidence=hash_chain at 10/40/80 VUs (k6 scenario write_core,
# POST /groups), RUNS times each; prints RPS/p50/p95 per run and the median, plus how many backends were waiting on
# a lock (sampled from pg_stat_activity every second) - the chain head row lock shows up as wait_event transactionid/tuple.
# Usage: PERF_DB=... PERF_OUT=... BASE=http://localhost:<port> tools/perf/chain-bench.sh <label>   (server running, hash_chain on)
set -euo pipefail
cd "$(dirname "$0")/../.."
. tools/perf/guard.sh
DB=${PERF_DB:-webkit_g6}; perf_guard_db "$DB"   # PRF-07: before any psql or load
L=${1:-chain}; OUT=${PERF_OUT:-.orch/g6}; RUNS=${RUNS:-3}; DUR=${DUR:-20}
for v in ${VUS_LIST:-10 40 80}; do
  for i in $(seq 1 "$RUNS"); do
    ( for _ in $(seq 1 "$DUR"); do docker compose exec -T db psql -X -U webkit "$DB" -Atc \
        "SELECT count(*) FILTER (WHERE wait_event_type='Lock'), count(*) FILTER (WHERE state='active') FROM pg_stat_activity WHERE datname=current_database()" 2>/dev/null; sleep 1; done ) > "$OUT/locks-$L-$v-$i.txt" &
    S=$!
    r=$(ONLY=write_core VUS=$v DUR=$DUR tools/perf/run.sh "$L-$v-$i" | awk '$1=="write_core"{print $2, $3, $4}')
    wait $S || true
    lw=$(awk -F'|' '{l+=$1; a+=$2; n++} END {if (n) printf "%.1f/%.1f", l/n, a/n}' "$OUT/locks-$L-$v-$i.txt")
    echo "$v $i $r $lw"
  done
done | tee "$OUT/chain-$L.txt"
echo "VUs  median RPS  p50  p95   (lock waiters/active backends, mean)"
python3 - "$OUT/chain-$L.txt" <<'PY'
import sys, statistics
rows = {}
for ln in open(sys.argv[1]):
    p = ln.split()
    if len(p) >= 5:
        rows.setdefault(int(p[0]), []).append((float(p[2]), float(p[3]), float(p[4]), p[5] if len(p) > 5 else '-'))
for v, rs in sorted(rows.items()):
    print('%-4d %10.1f %6.1f %6.1f   %s' % (v, statistics.median(r[0] for r in rs), statistics.median(r[1] for r in rs),
                                        statistics.median(r[2] for r in rs), ' '.join(r[3] for r in rs)))
PY
