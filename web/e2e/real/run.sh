#!/usr/bin/env bash
# E2E thật (R2): Postgres thật + binary Go thật + trình duyệt, không mockApi.
#   WEBKIT_DB_URL      (bắt buộc) URL superuser của một DB rỗng. App KHÔNG chạy bằng role này: như production, migrate dùng
#                      webkit_migrate và server dùng webkit_login (deploy/db-roles.sql). Ví dụ postgres://webkit:webkit@localhost:5432/webkit_e2e?sslmode=disable
#   E2E_RECREATE_DB=1  drop/create DB trước khi chạy (cần quyền; dùng cục bộ)
#   E2E_SERVER         đường dẫn binary đã build (mặc định: go build -tags e2e ./cmd/server -> .orch/e2e/server).
#                      Bản e2e có thêm plugin plugins/_e2edep (requires: [inventory]) cho luồng chặn tắt theo phụ thuộc;
#                      binary tự build ở ngoài cũng phải dùng `-tags e2e`.
#   E2E_DOCKER=1       chạy Playwright trong mcr.microsoft.com/playwright:v<bản @playwright/test đã cài>-noble --network host (như CI cục bộ)
#   E2E_PSQL           lệnh psql (mặc định: psql; nếu không có thì docker exec webkit-db-1 psql -U webkit)
# Cần: bản build apps/demo (`npm run build` trong web/).
set -euo pipefail
cd "$(dirname "$0")/../.."          # web/
ROOT=$(cd .. && pwd)
: "${WEBKIT_DB_URL:?set WEBKIT_DB_URL to an empty Postgres database}"
PORT=${E2E_PORT:-4174}; API_PORT=${E2E_API_PORT:-28380}; OPS_PORT=${E2E_OPS_PORT:-29390}
WORK="$ROOT/.orch/e2e"; mkdir -p "$WORK"
if [ -n "${E2E_PSQL:-}" ]; then PSQL=($E2E_PSQL)
elif command -v psql >/dev/null; then PSQL=(psql)
else PSQL=(docker exec -i webkit-db-1 psql -U webkit); fi
DBNAME=$(printf '%s' "$WEBKIT_DB_URL" | sed -E 's#^[^:]+://[^/]+/([^?]+).*#\1#')
BASE_URL=${WEBKIT_DB_URL%/*}
sql() { if [ "${PSQL[0]}" = psql ]; then psql "$1" -v ON_ERROR_STOP=1 -q "${@:2}"; else "${PSQL[@]}" -d "$DBNAME" -v ON_ERROR_STOP=1 -q "${@:2}"; fi; }
if [ "${E2E_RECREATE_DB:-}" = 1 ]; then
  if [ "${PSQL[0]}" = psql ]; then psql "$BASE_URL/postgres" -c "DROP DATABASE IF EXISTS $DBNAME WITH (FORCE)" -c "CREATE DATABASE $DBNAME"
  else "${PSQL[@]}" -d postgres -c "DROP DATABASE IF EXISTS $DBNAME WITH (FORCE)" -c "CREATE DATABASE $DBNAME"; fi
fi

SERVER=${E2E_SERVER:-$WORK/server}
if [ -z "${E2E_SERVER:-}" ]; then (cd "$ROOT" && CGO_ENABLED=0 go build -tags e2e -o "$SERVER" ./cmd/server); fi

k() { echo "1:$(head -c 32 /dev/zero | tr '\0' "$1" | base64)"; }
export WEBKIT_KEYS_PAGE_TOKEN="$(k a)" WEBKIT_KEYS_TOTP="$(k b)" WEBKIT_KEYS_CSRF="$(k c)" WEBKIT_KEYS_SSO_COOKIE="$(k d)"
export WEBKIT_KEYS_AUDIT_HMAC=0123456789abcdef0123456789abcdef
export WEBKIT_APP_BASE_URL="https://localhost:$PORT" WEBKIT_HTTP_ADDR=":$API_PORT" WEBKIT_SERVER_OPS_ADDR=":$OPS_PORT"
export WEBKIT_SERVER_TRUSTED_PROXIES=127.0.0.0/8 WEBKIT_LIMITS_API_PER_MINUTE=100000
# R-04: plugins/_e2edep has no plugins.capabilities.json entry; the e2e build (deploy_env dev) approves its first install
# from the manifest. Never in production (the server refuses to start with it).
export WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE=true
export WEBKIT_REDIS_URL=${WEBKIT_REDIS_URL:-redis://localhost:6379/0} WEBKIT_REDIS_PREFIX="wke2e:$$:" # docker compose up -d redis
export WEBKIT_SMTP_URL=${WEBKIT_SMTP_URL:-smtp://localhost:1025?tls=none}
# Plugin (runbook §2.1b): mỗi plugin một login role webkit_plugin_<id>. Như production, mật khẩu đặt qua env (Helm Secret
# <release>-plugin-db); `migrate` tạo/cập nhật role, grant và core_api allowlist, `serve` mở pool riêng bằng role đó.
pw() { printf 'e2e-%s-%s' "$1" "$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"; }
export WEBKIT_PLUGIN_INVENTORY_DB_PASSWORD="$(pw inventory)" WEBKIT_PLUGIN_E2EDEP_DB_PASSWORD="$(pw e2edep)"
cd "$ROOT"
# Role ít quyền như production: lỗi thiếu quyền (SQLSTATE 42501) phải lộ ra ở đây, không phải sau khi triển khai.
ADMIN_URL=$WEBKIT_DB_URL; MPW=$(pw migrate); APW=$(pw app)
sql "$ADMIN_URL" -v migrate_password="$MPW" -v app_password="$APW" < deploy/db-roles.sql
as() { printf '%s' "$ADMIN_URL" | sed -E "s#^([^:]+://)[^@]+@#\1$1:$2@#"; }
WEBKIT_DB_URL=$(as webkit_migrate "$MPW") "$SERVER" migrate
WEBKIT_DB_URL=$(as webkit_login "$APW"); export WEBKIT_DB_URL WEBKIT_MIGRATE_ON_START=false # như chart Helm: pod app không có DDL
INVITE=$("$SERVER" create-admin "${E2E_ADMIN_EMAIL:-e2e-admin@example.test}" "E2E Admin" | tail -1)
sql "$ADMIN_URL" < web/e2e/real/seed.sql

"$SERVER" serve > "$WORK/server.log" 2>&1 &
SPID=$!
trap 'kill $SPID 2>/dev/null || true' EXIT
for _ in $(seq 1 40); do curl -fs "http://localhost:$API_PORT/healthz" >/dev/null && break; sleep 0.5; done
curl -fs "http://localhost:$API_PORT/healthz" >/dev/null || { echo "server did not start"; tail -20 "$WORK/server.log"; exit 1; }

cd "$ROOT/web"
export E2E_INVITE_URL="$INVITE" E2E_PORT="$PORT" E2E_API="http://127.0.0.1:$API_PORT"
export E2E_ORIGIN=${E2E_ORIGIN:-$WEBKIT_APP_BASE_URL} # header Origin của test phải khớp app.base_url (CSRF)
if [ "${E2E_DOCKER:-}" = 1 ]; then
  # Image tag follows the installed @playwright/test version (browser builds must match).
  PWV=$(node -p "require('./node_modules/@playwright/test/package.json').version")
  docker run --rm --network host --user "$(id -u):$(id -g)" -v "$ROOT/web":/web -w /web \
    -e E2E_INVITE_URL -e E2E_PORT -e E2E_API -e E2E_ORIGIN -e HOME=/tmp \
    mcr.microsoft.com/playwright:v$PWV-noble npx playwright test -c e2e/playwright.real.config.ts "$@"
else
  npx playwright test -c e2e/playwright.real.config.ts "$@"
fi
# SQLSTATE 42501 = insufficient_privilege (pgx: "... (SQLSTATE 42501)"). A bare 42501 also matches timestamps and ids.
if grep -E 'SQLSTATE 42501|permission denied for' "$WORK/server.log"; then echo "the app role lacks a database privilege (see above)"; exit 1; fi
