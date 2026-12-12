#!/usr/bin/env bash
# Q1: what a batch write does to everyone else under hash_chain. k6 write_core (POST /groups) at VUS while a loop sends
# POST /users:batchInvite with 200 users (200 audit events in one transaction) back to back. Before Q1 the batch
# held the chain head from its first audit event to its commit (2 round trips per event); after, for one pgx batch.
# Usage: PERF_OUT=... BASE=... tools/perf/chain-batch.sh <label>   -> write_core RPS/p50/p95/p99 + batchInvite times (ms)
set -euo pipefail
cd "$(dirname "$0")/../.."
L=${1:-batch}; OUT=${PERF_OUT:-.orch/g6}; BASE=${BASE:-http://localhost:28080}; set -a; . "$OUT/tokens.env"; set +a
: > "$OUT/batchinvite-$L.txt"; rm -f "$OUT/.stop-$L"
( n=0; while [ ! -f "$OUT/.stop-$L" ]; do n=$((n+1))
    body=$(python3 -c "import json,sys; print(json.dumps({'items':[{'email':'q1b-%s-%d-%d@example.test'%(sys.argv[1],int(sys.argv[2]),i),'name':'Q1 Batch %d'%i,'locale':'en'} for i in range(200)]}))" "$L" "$n")
    curl -s -o /dev/null -w '%{http_code} %{time_total}\n' -X POST "$BASE/api/v1/users:batchInvite" \
      -H "Authorization: Bearer $TOKEN_ADMIN" -H 'Content-Type: application/json' -d "$body" >> "$OUT/batchinvite-$L.txt"
  done ) & B=$!
ONLY=write_core VUS=${VUS:-10} DUR=${DUR:-30} tools/perf/run.sh "$L" | awk 'NR==1 || $1=="write_core"'
touch "$OUT/.stop-$L"; wait $B; rm -f "$OUT/.stop-$L"
awk '{c[$1]++; t[NR]=$2*1000} END {n=asort(t); for (k in c) printf "batchInvite status %s x%d  ", k, c[k]; printf "\nbatchInvite ms: median %.0f max %.0f (n=%d)\n", t[int((n+1)/2)], t[n], n}' "$OUT/batchinvite-$L.txt"
