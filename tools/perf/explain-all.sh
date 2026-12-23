#!/usr/bin/env bash
# Q1: every query, two passes, both printed as tables.
#  1. inventory: EXPLAIN (GENERIC_PLAN) of EVERY sqlc query (core + plugins; explain_inventory.py), flags seq scans on the
#     large tables and sorts. Nothing is executed.
#  2. measured: EXPLAIN (ANALYZE, BUFFERS) with representative values for the list/filter/sort/keyset/count/search and
#     hot-path shapes, including the dynamic SQL (explain.sql: users/groups/rbac/audit/jobs/inventory/search/me).
# Usage: PERF_DB=webkit_q1perf tools/perf/explain-all.sh <label>     -> $OUT/explain-{inventory,analyze}-<label>.txt
# Data: tools/perf/setup.sh, optionally tools/perf/seed_scale.sql (2M audit events, hot tables).
set -euo pipefail
cd "$(dirname "$0")/../.."
. tools/perf/guard.sh
DB=${PERF_DB:-webkit_g6}; perf_guard_db "$DB"   # PRF-07: before any psql
L=${1:-run}; OUT=${PERF_OUT:-.orch/g6}; mkdir -p "$OUT"
PSQL="docker compose exec -T db psql -X -U webkit $DB"
BIG=$($PSQL -Atc "SELECT string_agg(c.relname, ',') FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname NOT IN ('pg_catalog','information_schema') AND c.relkind IN ('r','p') AND c.reltuples >= ${MIN_ROWS:-5000}")
python3 tools/perf/explain_inventory.py emit > "$OUT/explain-inventory-$L.sql"
$PSQL -q -f - < "$OUT/explain-inventory-$L.sql" > "$OUT/explain-inventory-$L.txt" 2>&1 || true
echo "== 1. generic plans of every sqlc query (seq scans only on tables with >= ${MIN_ROWS:-5000} rows: $BIG)"
BIG_TABLES="$BIG" python3 tools/perf/explain_inventory.py report "$OUT/explain-inventory-$L.txt" | tee "$OUT/explain-inventory-$L.table"
echo
echo "== 2. EXPLAIN (ANALYZE, BUFFERS) with representative values"
PERF_DB=$DB PERF_OUT=$OUT tools/perf/explain.sh "$L" | tee "$OUT/explain-analyze-$L.table"
