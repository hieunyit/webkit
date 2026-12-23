#!/usr/bin/env bash
# Cold start and RSS of the server built by setup.sh (PRF-07). Measures N cold starts (exec -> /readyz 200) and the
# RSS at ready; the last start is kept up RSS_WAIT s and sampled again (idle RSS). Only its own processes are stopped.
# Usage: PERF_DB=webkit_perf_x PERF_OUT=... tools/perf/startup.sh [label]   (N=10, RSS_WAIT=60, OPS=http://localhost:29090)
# Output: $OUT/startup-<label>.csv (run, ready_ms, rss_ready_mib) and median/min/max/CV on stdout.
set -euo pipefail
cd "$(dirname "$0")/../.."
. tools/perf/guard.sh
DB=${PERF_DB:-webkit_g6}; perf_guard_db "$DB"
L=${1:-startup}; OUT=${PERF_OUT:-.orch/g6}; N=${N:-10}; RSS_WAIT=${RSS_WAIT:-60}
OPS=${OPS:-http://localhost:${PERF_OPS_PORT:-29090}}
. "$OUT/env.sh"
# The server connects to whatever env.sh says, so that URL is what has to be a local throwaway DB.
url=${WEBKIT_DB_URL%%\?*}; hostport=${url#*@}; hostport=${hostport%%/*}
perf_guard_db "${url##*/}"; perf_guard_host "${hostport%:*}"
perf_check_load
tools/perf/env-capture.sh "$OUT/env-$L.txt" || true
if curl -fsS -o /dev/null "$OPS/readyz" 2>/dev/null; then echo "startup: something already answers on $OPS" >&2; exit 1; fi
PID=; trap '[[ -z $PID ]] || kill "$PID" 2>/dev/null || true' EXIT
rss() { awk '/^VmRSS:/{printf "%.1f", $2/1024}' "/proc/$PID/status"; }
echo "run,ready_ms,rss_ready_mib" > "$OUT/startup-$L.csv"
for i in $(seq 1 "$N"); do
  t0=$(date +%s%N)
  (cd "$OUT" && exec ./server serve) > "$OUT/startup-$L-server.log" 2>&1 & PID=$!
  until curl -fsS -o /dev/null "$OPS/readyz" 2>/dev/null; do
    kill -0 "$PID" 2>/dev/null || { echo "startup: server exited, see $OUT/startup-$L-server.log" >&2; exit 1; }
    (( $(date +%s%N) - t0 < 60000000000 )) || { echo "startup: not ready after 60 s" >&2; exit 1; }
    sleep 0.01
  done
  echo "$i,$(( ($(date +%s%N) - t0) / 1000000 )),$(rss)" >> "$OUT/startup-$L.csv"
  if (( i == N )); then sleep "$RSS_WAIT"; echo "idle RSS after ${RSS_WAIT}s: $(rss) MiB"; fi
  kill "$PID"; wait "$PID" 2>/dev/null || true; PID=
done
tools/perf/env-capture.sh --after "$OUT/env-$L.txt" || true
python3 - "$OUT/startup-$L.csv" <<'PY'
import csv, statistics, sys
rows = list(csv.DictReader(open(sys.argv[1])))
for k in ('ready_ms', 'rss_ready_mib'):
    v = [float(r[k]) for r in rows]
    cv = 100 * statistics.stdev(v) / statistics.mean(v) if len(v) > 1 else 0
    print('%-14s n=%d median %.1f min %.1f max %.1f CV %.1f%%' % (k, len(v), statistics.median(v), min(v), max(v), cv))
PY
