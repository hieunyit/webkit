#!/usr/bin/env bash
# PRF-13: size of the server binary built as deploy/Dockerfile builds it (linux/amd64, CGO off, -trimpath, -s -w),
# compared with the size recorded in tools/perf/bench/binary-size.txt. It warns above +10% and never fails on size.
# Update the record with `tools/perf/binary-size.sh --record` after accepting a change.
set -euo pipefail
cd "$(dirname "$0")/../.."
record=tools/perf/bench/binary-size.txt
out=$(mktemp)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$out" ./cmd/server
size=$(wc -c <"$out")
if [ "${1:-}" = "--record" ]; then
    echo "$size" >"$record"
fi
base=$(cat "$record")
awk -v s="$size" -v b="$base" 'BEGIN {
    printf "server binary (stripped): %d bytes (%.1f MiB), recorded %d (%.1f MiB), %+.1f%%\n", s, s/1048576, b, b/1048576, (s-b)*100/b
    if (s > b*1.1) print "::warning::server binary grew by more than 10% over tools/perf/bench/binary-size.txt"
}'
