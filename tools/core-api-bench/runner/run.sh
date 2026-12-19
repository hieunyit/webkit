#!/usr/bin/env bash
# core-api-bench: one command from an empty database to results (tools/core-api-bench/README.md).
#   tools/core-api-bench/run.sh small|standard|large [--save] [--keep] [--check <budgets file>] [-- corebench run flags]
# Creates wk_bench_<size> on the PostgreSQL 16 of docker compose (localhost:5432, webkit/webkit), builds the server and
# the runner in golang:1.26, migrates (which provisions the inventory plugin role), provisions the bench plugin role
# (webkit_plugin_corebench, every core_api view), seeds the size, VACUUM ANALYZE, runs every query file under its plugin
# role, then drops the database. --save copies the results to tools/core-api-bench/baselines/<size>/.
# Env: WK_BENCH_PG (host:port, default localhost:5432), WK_BENCH_PGUSER/WK_BENCH_PGPASSWORD (webkit/webkit),
#      WK_BENCH_DB (default wk_bench_<size>, must start with wk_bench_), WK_BENCH_WORK (build/output dir, default
#      ${TMPDIR:-/tmp}/core-api-bench), WK_BENCH_PSQL_IMAGE (postgres:16), WK_BENCH_GO_IMAGE (golang:1.26).
set -euo pipefail
BENCH=$(cd "$(dirname "$0")/.." && pwd)
REPO=$(cd "$BENCH/../.." && pwd)
SIZE=${1:-}; shift || true
SAVE=0; KEEP=0; CHECK=""; RUNARGS=()
while [ $# -gt 0 ]; do
  case "$1" in
    --save) SAVE=1 ;;
    --keep) KEEP=1 ;;
    --check) CHECK=${2:?--check needs a budgets file}; shift ;; # after the run: `corebench check`, exit 1 on a breach
    --) shift; RUNARGS=("$@"); break ;;
    *) echo "unknown argument $1" >&2; exit 2 ;;
  esac
  shift
done
# shellcheck source=../fixtures/sizes.sh
. "$BENCH/fixtures/sizes.sh" "$SIZE"

PG=${WK_BENCH_PG:-localhost:5432}; PGH=${PG%:*}; PGP=${PG##*:}
PGU=${WK_BENCH_PGUSER:-webkit}; export PGPASSWORD=${WK_BENCH_PGPASSWORD:-webkit}
DB=${WK_BENCH_DB:-wk_bench_$SIZE}
case "$DB" in wk_bench_*) ;; *) echo "WK_BENCH_DB must start with wk_bench_ (never a real database)" >&2; exit 2 ;; esac
WORK=${WK_BENCH_WORK:-${TMPDIR:-/tmp}/core-api-bench}
OUT=$WORK/out/$SIZE
mkdir -p "$WORK" "$OUT"
DSN="postgres://$PGU:$PGPASSWORD@$PGH:$PGP/$DB?sslmode=disable"
PSQL_IMAGE=${WK_BENCH_PSQL_IMAGE:-postgres:16}
GO_IMAGE=${WK_BENCH_GO_IMAGE:-golang:1.26}
PSQL=(docker run --rm -i --network host -e PGPASSWORD "$PSQL_IMAGE" psql -X -q -v ON_ERROR_STOP=1 -h "$PGH" -p "$PGP" -U "$PGU")
GO=(docker run --rm --network host -v "$REPO":/src -w /src -v webkit-gomod:/go/pkg/mod -v webkit-gobuild:/root/.cache/go-build
    -v "$WORK":/work -e GOFLAGS=-buildvcs=false -e CGO_ENABLED=0 "$GO_IMAGE")

# A transient registry disconnect should not invalidate a performance run.
# Retry only image acquisition, before the database or timings exist.
ensure_image() {
  local image=$1 attempt
  if docker image inspect "$image" >/dev/null 2>&1; then
    return
  fi
  for attempt in 1 2 3; do
    if docker pull "$image"; then
      return
    fi
    if [ "$attempt" -lt 3 ]; then
      sleep "$((attempt * 2))"
    fi
  done
  return 1
}

ensure_image "$PSQL_IMAGE"
ensure_image "$GO_IMAGE"

cleanup() {
  if [ "$KEEP" = 0 ]; then
    "${PSQL[@]}" -d postgres -c "DROP DATABASE IF EXISTS $DB WITH (FORCE)" || true
    # the bench role is cluster-wide; it only has grants in wk_bench_* databases (ignored if another one still uses it)
    "${PSQL[@]}" -d postgres -c "DROP ROLE IF EXISTS webkit_plugin_corebench" 2>/dev/null || true
  fi
}
trap cleanup EXIT

echo "== $SIZE: users=$USERS groups=$NGROUPS memberships=$MEMBERSHIPS resources=$RESOURCES audit=$AUDIT_ROWS/${AUDIT_MONTHS}mo jobs=$JOBS -> $DB"
"${GO[@]}" sh -c "go build -o /work/server ./cmd/server && go build -o /work/corebench ./go/internal/cmd/corebench && chown $(id -u):$(id -g) /work/server /work/corebench"
"${PSQL[@]}" -d postgres -c "DROP DATABASE IF EXISTS $DB WITH (FORCE)" -c "CREATE DATABASE $DB"

k() { echo "1:$(head -c 32 /dev/zero | tr '\0' "$1" | base64)"; } # throwaway keys: the bench never serves
cp "$REPO/webkit.yaml" "$WORK/webkit.yaml"
(cd "$WORK" && WEBKIT_DB_URL="$DSN" WEBKIT_APP_DEPLOY_ENV=dev WEBKIT_KEYS_PAGE_TOKEN="$(k a)" WEBKIT_KEYS_TOTP="$(k b)" \
  WEBKIT_KEYS_CSRF="$(k c)" WEBKIT_KEYS_SSO_COOKIE="$(k d)" ./server migrate)
"$WORK/corebench" provision -db "$DSN"

t0=$(date +%s)
"${PSQL[@]}" -d "$DB" -v users="$USERS" -v groups="$NGROUPS" -v memberships="$MEMBERSHIPS" -v resources="$RESOURCES" \
  -v audit_rows="$AUDIT_ROWS" -v audit_months="$AUDIT_MONTHS" -v jobs="$JOBS" < "$BENCH/fixtures/seed.sql"
"${PSQL[@]}" -d "$DB" < "$BENCH/fixtures/planner_variants.sql" # bench-only copies of the search functions without the planner settings
"${PSQL[@]}" -d "$DB" -c "VACUUM (ANALYZE)"
echo "seeded in $(( $(date +%s) - t0 )) s"

{
  echo "date_utc: $(date -u +%FT%TZ)"
  echo "git: $(git -C "$REPO" rev-parse HEAD 2>/dev/null || echo unknown)"
  echo "size: $SIZE"
  echo "cpu: $(lscpu 2>/dev/null | sed -n 's/^Model name: *//p' | head -1), $(nproc) logical CPUs"
  echo "memory: $(free -g 2>/dev/null | awk '/^Mem:/ {print $2 " GiB total, " $7 " GiB available"}')"
  echo "kernel: $(uname -sr)"
  echo "docker: $(docker version --format '{{.Server.Version}}' 2>/dev/null)"
  echo "postgres: $PGH:$PGP (shared instance: other databases may be active during the run)"
  echo "seed_seconds: $(( $(date +%s) - t0 ))"
  echo "load_before_run: $(cut -d" " -f1-3 /proc/loadavg)"
} > "$OUT/env.txt"

rm -rf "$OUT/explain"
if [ -n "$CHECK" ]; then RUNARGS+=(-check-pruning); fi
"$WORK/corebench" run -db "$DSN" -queries "$BENCH/queries" -out "$OUT" "${RUNARGS[@]}"
echo "load_after_run: $(cut -d" " -f1-3 /proc/loadavg)" >> "$OUT/env.txt"
echo "results: $OUT/summary.md"
if [ "$SAVE" = 1 ]; then
  rm -rf "$BENCH/baselines/$SIZE"; mkdir -p "$BENCH/baselines/$SIZE"
  cp -r "$OUT"/. "$BENCH/baselines/$SIZE/"
  echo "saved to tools/core-api-bench/baselines/$SIZE"
fi
if [ -n "$CHECK" ]; then # the budgets of tools/core-api-bench/budgets/: a breach, an error or a differing result fails the run
  "$WORK/corebench" check -results "$OUT/results.json" -budgets "$CHECK" | tee "$OUT/budgets.txt"
fi
