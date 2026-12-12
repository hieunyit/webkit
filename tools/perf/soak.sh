#!/usr/bin/env bash
# Soak test (P5): steady mixed load (k6 scenario "soak") for SOAK_DUR at SOAK_RPS, sampling go_goroutines and
# process_resident_memory_bytes from the server's ops metrics endpoint every minute. A leak shows as a steady climb.
# Usage: SOAK_DUR=10m SOAK_RPS=100 tools/perf/soak.sh [label]   (perf env from setup.sh, server running; OPS default :29090)
# Output: $OUT/soak-<label>.csv (time, goroutines, rss MiB) + the run.sh table for the soak scenario.
set -euo pipefail
cd "$(dirname "$0")/../.."
L=${1:-soak}; OUT=${PERF_OUT:-.orch/g6}; OPS=${OPS:-http://localhost:29090}
SOAK_DUR=${SOAK_DUR:-10m}; export SOAK_DUR SOAK_RPS=${SOAK_RPS:-100}
sample() {
  curl -fsS "$OPS/metrics" | awk -v t="$(date -u +%FT%TZ)" '/^go_goroutines /{g=$2} /^process_resident_memory_bytes /{r=$2} END{printf "%s,%d,%.1f\n", t, g, r/1048576}'
}
echo "time,goroutines,rss_mib" > "$OUT/soak-$L.csv"
sample | tee -a "$OUT/soak-$L.csv"
( while sleep 60; do sample >> "$OUT/soak-$L.csv" || true; done ) & SAMPLER=$!
trap 'kill $SAMPLER 2>/dev/null || true' EXIT
ONLY=soak tools/perf/run.sh "$L"
kill $SAMPLER 2>/dev/null || true
sleep 5   # let in-flight requests and the dispatcher settle before the end sample
sample | tee -a "$OUT/soak-$L.csv"
