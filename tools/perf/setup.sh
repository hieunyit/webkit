#!/usr/bin/env bash
# Perf environment (G6): fresh DB webkit_perf, migrate, seed (50k users/resources/jobs, 200k audit events), start server.
# Usage: tools/perf/setup.sh [--i-know]   (PERF_DB, PERF_DB_HOST, PERF_OUT, PERF_DB_PORT, PERF_HTTP_PORT, PERF_OPS_PORT optional; from repo root; needs docker + the compose db up). Writes .orch/g6/{env.sh,tokens.env,env.txt}.
# Guard (PRF-07): PERF_DB must match ^webkit_(perf|bench|soak|g6)[a-z0-9_]*$ (the dev DB `webkit` is refused BEFORE anything
# is dropped), and PERF_DB_HOST must be local unless --i-know. The DB is DROPPED and recreated. If setup fails midway the
# half-built DB is dropped again (KEEP=1 keeps it); after success it stays for the server and tools/perf/teardown.sh removes it.
set -euo pipefail
cd "$(dirname "$0")/../.."
[[ ${1-} == --i-know ]] && export PERF_I_KNOW=1
. tools/perf/guard.sh
DB=${PERF_DB:-webkit_g6}; OUT=${PERF_OUT:-.orch/g6}; DBHOST=${PERF_DB_HOST:-localhost}
perf_guard_db "$DB"; perf_guard_host "$DBHOST"
mkdir -p $OUT
GO="docker run --rm --network host -v $PWD:/src -w /src -v webkit-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false golang:1.26"
PSQL="docker compose exec -T db psql -v ON_ERROR_STOP=1 -U webkit"
docker compose exec -T db dropdb -U webkit --if-exists --force "$DB"
docker compose exec -T db createdb -U webkit "$DB"
if [[ ${KEEP:-} != 1 ]]; then
  trap 'rc=$?; if [ $rc -ne 0 ]; then echo "setup failed: dropping $DB (KEEP=1 keeps it)" >&2; docker compose exec -T db dropdb -U webkit --if-exists --force "$DB" || true; fi' EXIT
fi
$GO go build -o $OUT/server ./cmd/server
$GO go build -o $OUT/hashpw ./go/internal/cmd/hashpw
k() { echo "1:$(head -c 32 /dev/zero | tr '\0' "$1" | base64)"; }
cat > $OUT/env.sh <<EOT
export WEBKIT_DB_URL='postgres://webkit:webkit@$DBHOST:${PERF_DB_PORT:-5432}/$DB?sslmode=disable'
export WEBKIT_KEYS_PAGE_TOKEN='$(k a)' WEBKIT_KEYS_TOTP='$(k b)' WEBKIT_KEYS_CSRF='$(k c)' WEBKIT_KEYS_SSO_COOKIE='$(k d)'
export WEBKIT_REDIS_URL='${PERF_REDIS_URL:-redis://localhost:6379/0}' WEBKIT_REDIS_PREFIX='wkperf:$DB:'
export WEBKIT_SMTP_URL='smtp://localhost:1025?tls=none'
export WEBKIT_POLICIES_MFA_REQUIRED=false WEBKIT_HTTP_ADDR=:${PERF_HTTP_PORT:-28080} WEBKIT_SERVER_OPS_ADDR=:${PERF_OPS_PORT:-29090} WEBKIT_SERVER_TRUSTED_PROXIES=127.0.0.0/8 WEBKIT_LIMITS_API_PER_MINUTE=100000
EOT
cp webkit.yaml $OUT/webkit.yaml
. $OUT/env.sh
(cd $OUT && ./server migrate)
TA="wk_$(openssl rand -hex 16)"; TS="wk_$(openssl rand -hex 16)"
PW='Perf-Passw0rd!x1'
H=$($OUT/hashpw "$PW")
printf 'TOKEN_ADMIN=%s\nTOKEN_SCOPED=%s\nLOGIN_EMAIL=perf-admin@example.test\nLOGIN_PASSWORD=%s\n' "$TA" "$TS" "$PW" > $OUT/tokens.env
$PSQL "$DB" -v pwhash="$H" -v tok_admin="$TA" -v tok_scoped="$TS" < tools/perf/seed.sql
PERF_DB=$DB tools/perf/env-capture.sh $OUT/env.txt || true
echo "seeded $DB; remove it afterwards with: PERF_DB=$DB tools/perf/teardown.sh"
echo "start: (cd $OUT && . ./env.sh && ./server serve)"
