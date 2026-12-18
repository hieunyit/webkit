#!/usr/bin/env bash
# PR-15B: write cost of audit_events_range_idx on bench database $1 (3 interleaved rounds).
set -euo pipefail
DB=${1:?bench database}
P="docker exec -i webkit-db-1 psql -X -q -U webkit -d $DB"
for r in 1 2 3; do
  for m in with without; do
    if [ $m = with ]; then pre="SELECT 1"; else pre="DROP INDEX core.audit_events_range_idx"; fi
    $P -v mode="'$m'" -v prelude="'$pre'" < "$(dirname "$0")/write_impact_audit.sql" 2>&1 | grep NOTICE || true
  done
done
