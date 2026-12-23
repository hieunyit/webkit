#!/usr/bin/env bash
# Q1: median of N runs of selected explain.sql entries (the box is shared: one EXPLAIN ANALYZE is noisy).
# Usage: PERF_DB=... RUNS=3 tools/perf/explain-median.sh A10 Q-A12 ...   -> id, median ms, all runs
set -euo pipefail
cd "$(dirname "$0")/../.."
. tools/perf/guard.sh
DB=${PERF_DB:-webkit_g6}; perf_guard_db "$DB"   # PRF-07: before any psql (EXPLAIN ANALYZE executes)
RUNS=${RUNS:-3}
for id in "$@"; do
  blk=$(awk -v id="$id" '$1=="\\echo" && $2=="@@" {on=($3==id)} on' tools/perf/explain.sql)
  [ -n "$blk" ] || { echo "$id: not in explain.sql" >&2; continue; }
  ts=()
  for _ in $(seq 1 "$RUNS"); do
    ts+=("$( (echo '\set a '"'"'00000000-0000-0000-0000-000000000000'"'"''; echo '\set u '"'"'01900000-0000-7000-8000-00000000f001'"'"''; echo "$blk") \
      | docker compose exec -T db psql -X -q -U webkit "$DB" 2>/dev/null | grep -o 'Execution Time: [0-9.]*' | grep -o '[0-9.]*$' | tail -1)")
  done
  printf '%-8s %10s   (%s)\n' "$id" "$(printf '%s\n' "${ts[@]}" | sort -n | sed -n "$(( (RUNS+1)/2 ))p")" "${ts[*]}"
done
