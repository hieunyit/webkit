#!/usr/bin/env bash
# Build two real servers and share only disposable PostgreSQL and Redis instances.
set -euo pipefail
cd "$(dirname "$0")/../.."
baseline=3b6dd133d6ba1a5da1ff028e3e667b37096d525d # master after PR #58
tmp=$(mktemp -d)
cleanup() {
  for pid in $(jobs -pr); do kill "$pid" || true; done
  wait || true
  if [[ -n ${pg:-} ]]; then docker rm -fv "$pg" >/dev/null; fi
  if [[ -n ${redis:-} ]]; then docker rm -fv "$redis" >/dev/null; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
echo "Rolling upgrade: $baseline -> $(git rev-parse HEAD)"
mkdir "$tmp/src"
git archive "$baseline" | tar -xC "$tmp/src"
(cd "$tmp/src" && go build -o "$tmp/old" ./cmd/server)
go build -o "$tmp/new" ./cmd/server

pg=$(docker run -d -p 127.0.0.1::5432 -e POSTGRES_USER=webkit -e POSTGRES_PASSWORD=webkit \
  public.ecr.aws/docker/library/postgres:16-alpine@sha256:32d89e53fae4fdd5b1dfc4d5b3bab30ddc63bc11828467ac89f80e4fcb9ae585)
redis=$(docker run -d -p 127.0.0.1::6379 \
  public.ecr.aws/docker/library/redis:7.2-alpine@sha256:2f66de68111e64c3927859f158f8e666066dae2b97d9f82770a6f37a5aa1c335)
for _ in {1..60}; do
  if docker exec "$pg" pg_isready -q -h 127.0.0.1 -U webkit; then break; fi
  sleep 1
done
sql() { docker exec -i "$pg" psql -XqAt -v ON_ERROR_STOP=1 -U webkit "$@"; }
sql -v migrate_password=mig -v app_password=app <deploy/db-roles.sql
db="$(docker port "$pg" 5432/tcp)/webkit?sslmode=disable"
key="1:$(openssl rand -base64 32)"
token="wk_$(openssl rand -hex 16)"
common=(env -i "PATH=$PATH" WEBKIT_MIGRATE_ON_START=false WEBKIT_SERVER_OPS_ADDR=-
  WEBKIT_POLICIES_MFA_REQUIRED=false "WEBKIT_REDIS_URL=redis://$(docker port "$redis" 6379/tcp)/0"
  "WEBKIT_KEYS_TOTP=$key" "WEBKIT_KEYS_CSRF=$key" "WEBKIT_KEYS_SSO_COOKIE=$key" "WEBKIT_KEYS_PAGE_TOKEN=$key")
migrate() {
  "${common[@]}" "WEBKIT_DB_URL=postgres://webkit_migrate:mig@$db" "$tmp/$1" migrate
}
start() {
  "${common[@]}" "WEBKIT_DB_URL=postgres://webkit_login:app@$db" "WEBKIT_HTTP_ADDR=127.0.0.1:$2" \
    "$tmp/$1" serve >"$tmp/$1.log" 2>&1 &
  pid=$!
  for _ in {1..45}; do
    kill -0 "$pid" 2>/dev/null || break
    if curl -fs --max-time 2 "http://127.0.0.1:$2/readyz" >/dev/null; then return; fi
    sleep 1
  done
  cat "$tmp/$1.log" >&2
  exit 1
}
groups() {
  curl --fail-with-body -sS --max-time 15 -H "Authorization: Bearer $token" \
    "http://127.0.0.1:$1/api/v1/groups$2" "${@:3}"
}
create_group() {
  groups "$1" "" -H 'Content-Type: application/json' -d "{\"name\":\"$2\"}" | jq -er '.id | strings | select(length>0)'
}
check_group() {
  groups "$1" "/$2" | jq -e --arg id "$2" --arg name "$3" '.id == $id and .name == $name'
}

old=18081
new=18082
migrate old
sql -v tok="$token" <tools/contract/seed-admin.sql
start old "$old"
old_pid=$pid
before=$(create_group "$old" before)
marker="SELECT to_regclass('core.service_account_controllers') IS NOT NULL"
[[ $(sql -c "$marker") == f ]]
migrate new
[[ $(sql -c "$marker") == t ]]
start new "$new"
new_pid=$pid
check_group "$new" "$before" before
current=$(create_group "$new" current)
check_group "$old" "$current" current
legacy=$(create_group "$old" legacy)
check_group "$new" "$legacy" legacy

# Image rollback, no schema downgrade.
# A graceful SIGTERM shutdown exits 0 (go/webkit app.go: the signal context ends serve, which returns nil). 143 is
# accepted too in case the signal lands before the handler is installed; any other status is a real failure.
stop_server() {
  local status=0
  kill "$1"
  wait "$1" || status=$?
  if [[ $status -ne 0 && $status -ne 143 ]]; then
    echo "server $1 exited with status $status on SIGTERM" >&2
    exit 1
  fi
}
stop_server "$old_pid"
stop_server "$new_pid"
start old "$old"
check_group "$old" "$current" current
after=$(create_group "$old" after)
check_group "$old" "$after" after
[[ $(sql -c "$marker") == t ]]
echo 'Rolling upgrade and image rollback passed'
