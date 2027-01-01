#!/usr/bin/env bash
# Build two real servers and share only disposable PostgreSQL and Redis instances. The old server is the baseline
# below, the new one is the working tree. Both are tools/contract/testdata/rolling-server (the core, inventory and a
# fixture plugin with runner routes and a job). Check group CRUD, runner compatibility, job claim and lease takeover,
# an idempotent retry of a route that must not replay its secret, and image rollback. Then, on a separate database and
# Redis namespace, check the fixture's own enrollment switch (ROLLING_ENROLLMENT_GATE) and legacy claim calls on old and
# new pods. The switch is fixture code: this part does not test a way of pausing enrollment in the product.
set -euo pipefail
cd "$(dirname "$0")/../.."
# Baseline policy (docs/en/runbook.md): the latest release tag. ROLLING_BASELINE overrides it.
baseline=${ROLLING_BASELINE:-v1.0.0}
tmp=$(mktemp -d)
cleanup() {
  status=$?
  if [[ $status -ne 0 ]]; then tail -n 40 "$tmp"/*.log >&2 2>/dev/null || true; fi
  for pid in $(jobs -pr); do kill "$pid" || true; done
  wait || true
  if [[ -n ${pg:-} ]]; then docker rm -fv "$pg" >/dev/null; fi
  if [[ -n ${redis:-} ]]; then docker rm -fv "$redis" >/dev/null; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
fail() {
  echo "rolling upgrade: $*" >&2
  exit 1
}
echo "Rolling upgrade: $baseline ($(git rev-parse "$baseline^{commit}")) -> working tree at $(git rev-parse HEAD)"
mkdir "$tmp/src"
git archive "$baseline" | tar -xC "$tmp/src"
server=tools/contract/testdata/rolling-server
mkdir -p "$tmp/src/$(dirname "$server")"
rm -rf "${tmp:?}/src/$server"
cp -R "$server" "$tmp/src/$server"
(cd "$tmp/src" && go build -o "$tmp/old" "./$server")
# newest_migration TREE: the version of the newest core migration file of a source tree.
newest_migration() { find "$1/go/internal/migrations/core" -name '[0-9]*.sql' -printf '%f\n' | cut -d_ -f1 | sort | tail -n1; }
old_schema=$(newest_migration "$tmp/src")
new_schema=$(newest_migration .)
[[ -n $old_schema && -n $new_schema ]] || fail "no core migrations found"
[[ $new_schema -ge $old_schema ]] || fail "the working tree has fewer core migrations than the baseline"
go build -o "$tmp/new" "./$server"

# TLS of the listener, the machine CA and one runner certificate (machine_tx requires direct mTLS).
ec_key() { openssl ecparam -genkey -name prime256v1 -noout -out "$1" 2>/dev/null; }
ec_key "$tmp/tls.key"
openssl req -x509 -new -key "$tmp/tls.key" -out "$tmp/tls.crt" -days 1 -subj /CN=127.0.0.1 \
  -addext subjectAltName=IP:127.0.0.1 2>/dev/null
ec_key "$tmp/ca.key"
# The credential exchange issues a leaf valid for 24 hours.
openssl req -x509 -new -key "$tmp/ca.key" -out "$tmp/ca.crt" -days 2 -subj /CN=rolling-machine-ca \
  -addext basicConstraints=critical,CA:TRUE -addext keyUsage=critical,keyCertSign,cRLSign 2>/dev/null
ec_key "$tmp/runner.key"
openssl req -new -key "$tmp/runner.key" -subj /CN=rolling-runner -out "$tmp/runner.csr"
printf 'keyUsage=critical,digitalSignature\nextendedKeyUsage=clientAuth\n' >"$tmp/runner.ext"
openssl x509 -req -in "$tmp/runner.csr" -CA "$tmp/ca.crt" -CAkey "$tmp/ca.key" -set_serial 2 -days 1 \
  -extfile "$tmp/runner.ext" -out "$tmp/runner.crt" 2>/dev/null

pg=$(docker run -d -p 127.0.0.1::5432 -e POSTGRES_USER=webkit -e POSTGRES_PASSWORD=webkit \
  public.ecr.aws/docker/library/postgres:16-alpine@sha256:32d89e53fae4fdd5b1dfc4d5b3bab30ddc63bc11828467ac89f80e4fcb9ae585)
redis=$(docker run -d -p 127.0.0.1::6379 \
  public.ecr.aws/docker/library/redis:7.2-alpine@sha256:2f66de68111e64c3927859f158f8e666066dae2b97d9f82770a6f37a5aa1c335)
for _ in {1..60}; do
  if docker exec "$pg" pg_isready -q -h 127.0.0.1 -U webkit; then break; fi
  sleep 1
done
database=webkit
redis_db=0
pg_addr=$(docker port "$pg" 5432/tcp)
redis_addr=$(docker port "$redis" 6379/tcp)
sql() { docker exec -i "$pg" psql -XqAt -v ON_ERROR_STOP=1 -U webkit -d "$database" "$@"; }
db_url() { echo "postgres://$1@$pg_addr/$database?sslmode=disable"; }
key="1:$(openssl rand -base64 32)"
token="wk_$(openssl rand -hex 16)"
origin=https://rolling.example.test
common=(env -i "PATH=$PATH" WEBKIT_MIGRATE_ON_START=false WEBKIT_SERVER_OPS_ADDR=- "WEBKIT_APP_BASE_URL=$origin"
  WEBKIT_POLICIES_MFA_REQUIRED=false
  WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE=true
  "WEBKIT_TLS_CERT_FILE=$tmp/tls.crt" "WEBKIT_TLS_KEY_FILE=$tmp/tls.key"
  "WEBKIT_MACHINE_CA_FILE=$tmp/ca.crt" "WEBKIT_MACHINE_CA_KEY_FILE=$tmp/ca.key"
  "WEBKIT_KEYS_TOTP=$key" "WEBKIT_KEYS_CSRF=$key" "WEBKIT_KEYS_SSO_COOKIE=$key" "WEBKIT_KEYS_PAGE_TOKEN=$key")
migrate() {
  "${common[@]}" "WEBKIT_DB_URL=$(db_url webkit_migrate:mig)" "WEBKIT_REDIS_URL=redis://$redis_addr/$redis_db" "$tmp/$1" migrate
}
# start NAME PORT: sets pid.
start() {
  "${common[@]}" "WEBKIT_DB_URL=$(db_url webkit_login:app)" "WEBKIT_REDIS_URL=redis://$redis_addr/$redis_db" \
    "WEBKIT_HTTP_ADDR=127.0.0.1:$2" "ROLLING_ENROLLMENT_GATE=$tmp/enrollment-$1" \
    "$tmp/$1" serve >>"$tmp/$1.log" 2>&1 &
  pid=$!
  for _ in {1..45}; do
    kill -0 "$pid" 2>/dev/null || break
    if curl -fs --max-time 2 --cacert "$tmp/tls.crt" "https://127.0.0.1:$2/readyz" >/dev/null; then return; fi
    sleep 1
  done
  fail "$1 did not become ready"
}
api() { curl -sS --max-time 15 --cacert "$tmp/tls.crt" "$@"; }
groups() {
  api --fail-with-body -H "Authorization: Bearer $token" "https://127.0.0.1:$1/api/v1/groups$2" "${@:3}"
}
create_group() {
  groups "$1" "" -H 'Content-Type: application/json' -d "{\"name\":\"$2\"}" | jq -er '.id | strings | select(length>0)'
}
check_group() {
  groups "$1" "/$2" | jq -e --arg id "$2" --arg name "$3" '.id == $id and .name == $name' >/dev/null
}
# wait_sql QUERY EXPECTED [SECONDS]: poll (up to SECONDS, default 60) until the query returns EXPECTED.
wait_sql() {
  local got= deadline=$((SECONDS + ${3:-60}))
  while ((SECONDS < deadline)); do
    got=$(sql -c "$1")
    [[ $got == "$2" ]] && return
    sleep 0.2
  done
  fail "want '$2', got '$got' from: $1"
}

# A graceful SIGTERM shutdown exits 0 (go/webkit app.go: the signal context ends serve, which returns nil). 143 is
# accepted too in case the signal lands before the handler is installed; any other status is a real failure.
stop_server() {
  local status=0
  kill "$1"
  wait "$1" || status=$?
  if [[ $status -ne 0 && $status -ne 143 ]]; then
    fail "server $1 exited with status $status on SIGTERM"
  fi
}
admin=01900000-0000-7000-8000-00000000c001
runner=01900000-0000-7000-8000-00000000d001
scope=01900000-0000-7000-8000-00000000d002
machine_sa=01900000-0000-7000-8000-00000000d003
token_sa=01900000-0000-7000-8000-00000000d004
role=01900000-0000-7000-8000-00000000d005
manage_role=01900000-0000-7000-8000-00000000d006
fresh_runner=01900000-0000-7000-8000-00000000d007
machine_token="wkmt_$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=')"
session=$(openssl rand -hex 32)

old=18081
new=18082
schema_version="SELECT max(version_id) FROM core.goose_db_version WHERE is_applied"
leaf=$(openssl x509 -in "$tmp/runner.crt" -outform DER | sha256sum | cut -d' ' -f1)
seed_baseline() {
  sql -v migrate_password=mig -v app_password=app <deploy/db-roles.sql
  migrate old
  [[ $(sql -c "$schema_version") == "$old_schema" ]] || fail "baseline migrate did not reach $old_schema"
  sql -v tok="$token" <tools/contract/seed-admin.sql
  # The first start records the plugins. Set fixture approval, then migrate to grant core_api functions.
  start old "$old"
  stop_server "$pid"
  [[ $(sql -c "SELECT count(*) FROM core.plugins WHERE id='rollfix'") == 1 ]] || fail "the fixture plugin is not installed"
  sql -c "UPDATE core.plugin_grants SET human_tx=true, machine_tx=true WHERE plugin_id='rollfix';
    UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{\"human_tx\":true,\"machine_tx\":true}'::jsonb WHERE id='rollfix'"
  migrate old
  sql <<SQL
INSERT INTO core.roles(id,name) VALUES ('$role','rolling-runner'), ('$manage_role','rolling-runner-manager');
INSERT INTO core.role_permissions(role_id,permission_code) VALUES ('$role','rollfix:runner'), ('$manage_role','rollfix:manage');
INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES ('$machine_sa','rolling-machine','$admin'),
  ('$token_sa','rolling-tokens','$admin');
INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id)
  VALUES ('service_account','$machine_sa','$role','rollfix','group','$scope'),
    ('user','$admin','$manage_role','rollfix','group','$scope');
INSERT INTO core.machine_credentials(plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,env,
  protocol,generation,token_hash,certificate_hash,expires_at) VALUES ('rollfix','$runner','$machine_sa','$admin','group',
  '$scope','prod','1',nextval('core.machine_generation'),sha256(convert_to('$machine_token','UTF8')),
  '\x$leaf'::bytea,now()+interval '1 day');
INSERT INTO core.sessions(id_hash,user_id,state,expires_at,elevated_until) VALUES
  (sha256(convert_to('$session','UTF8')),'$admin','active',now()+interval '1 hour',now()+interval '1 hour');
SQL
}

# claim PORT [RUNNER TOKEN CERT_NAME EXPECTED]: one machine request (mTLS client certificate + runner token).
claim() {
  local status runner_id=${2:-$runner} credential=${3:-$machine_token} cert_name=${4:-runner} expected=${5:-204}
  status=$(api -o /dev/null -w '%{http_code}' --cert "$tmp/$cert_name.crt" --key "$tmp/$cert_name.key" \
    -H "Authorization: Bearer $credential" -H 'Content-Type: application/json' \
    -d "{\"runner_id\":\"$runner_id\",\"scope_id\":\"$scope\"}" "https://127.0.0.1:$1/api/v1/rollfix/claim")
  [[ $status == "$expected" ]] || fail "machine request for $runner_id on port $1: expected $expected, got $status"
  echo "machine request for $runner_id on port $1: $status"
}

runner_set() {
  sql -c "SELECT runner_id || ':' || generation FROM core.machine_credentials WHERE plugin_id='rollfix' ORDER BY runner_id"
}
issued_count() {
  sql -c "SELECT count(*) FROM core.audit_events WHERE action='auth.machine_issued' AND result='success' AND scope_module='rollfix'"
}
csrf_for() {
  api --fail-with-body -H "Cookie: __Host-session=$session" "https://127.0.0.1:$1/api/v1/auth/sessions/current" |
    jq -er .csrf_token
}
request_enrollment() {
  local csrf
  csrf=$(csrf_for "$1")
  api -o "$tmp/enrollment.json" -w '%{http_code}' -H "Cookie: __Host-session=$session" -H "Origin: $origin" \
    -H "Csrf-Token: $csrf" -H 'Content-Type: application/json' \
    -d "{\"runner_id\":\"$2\",\"scope_id\":\"$scope\"}" "https://127.0.0.1:$1/api/v1/rollfix/enroll"
}
enroll_fresh() {
  local port=$1 status enrollment
  [[ $(sql -c "SELECT count(*) FROM core.machine_credentials WHERE runner_id='$fresh_runner'") == 0 ]] ||
    fail "runner $fresh_runner already exists before enrollment"
  status=$(request_enrollment "$port" "$fresh_runner")
  [[ $status == 201 ]] || fail "enrollment of runner $fresh_runner on port $port: expected 201, got $status"
  enrollment=$(jq -er '.token | strings | select(startswith("wken_"))' "$tmp/enrollment.json")
  rm "$tmp/enrollment.json"
  ec_key "$tmp/fresh.key"
  openssl req -new -key "$tmp/fresh.key" -subj "/CN=$fresh_runner" -out "$tmp/fresh.csr"
  jq -n --arg runner "$fresh_runner" --rawfile csr "$tmp/fresh.csr" \
    '{plugin_id:"rollfix",runner_id:$runner,csr_pem:$csr}' >"$tmp/exchange.json"
  status=$(api -o "$tmp/credential.json" -w '%{http_code}' -H "Authorization: Bearer $enrollment" \
    -H 'Content-Type: application/json' --data-binary "@$tmp/exchange.json" \
    "https://127.0.0.1:$port/api/v1/auth/machine-enrollments")
  [[ $status == 200 ]] || fail "credential exchange for runner $fresh_runner on port $port: expected 200, got $status"
  fresh_token=$(jq -er '.token | strings | select(startswith("wkmt_"))' "$tmp/credential.json")
  jq -er '.certificate_pem | strings | select(length>0)' "$tmp/credential.json" >"$tmp/fresh.crt"
  rm "$tmp/credential.json"
  [[ $(sql -c "SELECT count(*) FROM core.machine_credentials WHERE plugin_id='rollfix' AND runner_id='$fresh_runner'
    AND service_account_id IS NULL AND owner_user_id IS NULL AND enrolled_by='$admin' AND certificate_hash IS NOT NULL") == 1 ]] ||
    fail "runner $fresh_runner does not have a fresh managed credential"
  echo "enrolled and issued managed credential for runner $fresh_runner on port $port"
}
check_switch_off() {
  local port=$1 status runner_id
  for runner_id in "$fresh_runner" "$runner"; do
    status=$(request_enrollment "$port" "$runner_id")
    [[ $status == 503 ]] || fail "fixture enrollment switch off, $runner_id on port $port: expected 503, got $status"
  done
  [[ $(runner_set) == "$saved_runners" && $(issued_count) == "$saved_issuance" ]] ||
    fail "runner IDs, generations or successful issuance changed with the fixture enrollment switch off on port $port"
  echo "new enrollment and re-enrollment on port $port: 503, runner IDs and generations unchanged ($saved_runners)"
}

# job NAME [RELEASE]: enqueue one rollfix.hold job that runs until the release file exists; prints its id.
job() {
  local id
  id=$(sql -c "SELECT gen_random_uuid()")
  sql -c "INSERT INTO core.jobs(id,name,module,payload) VALUES ('$id','rollfix.hold','rollfix',
    jsonb_build_object('log','$tmp/runs','release','${2:-$tmp/release-$1}'))"
  echo "$id"
}
job_state() { echo "SELECT status || ' ' || attempt FROM core.jobs WHERE id='$1'"; }
runs() { grep -c "^$1 " "$tmp/runs" || true; }

seed_baseline
echo "== compatibility rehearsal: old only, legacy runner and a job whose pod dies"
start old "$old"
old_pid=$pid
claim "$old"
before=$(create_group "$old" before)
orphan=$(job orphan)
wait_sql "$(job_state "$orphan")" "running 1"
kill -9 "$old_pid"
wait "$old_pid" || true

echo "== upgrade: new pod takes over the old pod's lease"
if [[ $new_schema == "$old_schema" ]]; then
  echo "no core schema change since $baseline: old and new pods share its schema"
fi
migrate new
[[ $(sql -c "$schema_version") == "$new_schema" ]] || fail "upgrade did not reach $new_schema"
start new "$new"
new_pid=$pid
touch "$tmp/release-orphan"
sql -c "UPDATE core.jobs SET lease_until=now()-interval '1 second' WHERE id='$orphan'"
wait_sql "$(job_state "$orphan")" "succeeded 2"

echo "== mixed pods"
start old "$old"
old_pid=$pid
check_group "$new" "$before" before
current=$(create_group "$new" current)
check_group "$old" "$current" current
legacy=$(create_group "$old" legacy)
check_group "$new" "$legacy" legacy
for _ in 1 2 3; do
  claim "$new" # request ticket
  claim "$old" # proof bound to the plugin transaction
done
wait_sql "SELECT count(*) FROM core.machine_tx_proofs" 0

# v1.0.0 cannot authenticate a core-managed identity. Baselines that include that migration can.
expected_fresh_on_old=401
if [[ $old_schema -ge 202612291601 ]]; then expected_fresh_on_old=204; fi
touch "$tmp/enrollment-new"
enroll_fresh "$new"
claim "$new" "$fresh_runner" "$fresh_token" fresh 204
claim "$old" "$fresh_runner" "$fresh_token" fresh "$expected_fresh_on_old"
rm "$tmp/enrollment-new"

# A live lease is left alone by both pods across a reclaim round (every 15 s), and the job runs once.
held=$(job held)
wait_sql "$(job_state "$held")" "running 1"
sleep 17
[[ $(sql -c "$(job_state "$held")") == "running 1" && $(runs "$held") == 1 ]] || fail "live lease was taken over"
touch "$tmp/release-held"
wait_sql "$(job_state "$held")" "succeeded 1"

# Two claimers on one queue: every job runs exactly once, and none waits for a redispatch (1 minute): each pod releases
# a stream entry it cannot claim. Past the wait, the jobs that did not finish are printed.
touch "$tmp/release-now"
sql -c "INSERT INTO core.jobs(id,name,module,payload) SELECT gen_random_uuid(),'rollfix.hold','rollfix',
  jsonb_build_object('log','$tmp/runs','release','$tmp/release-now','batch',true) FROM generate_series(1,40)"
batch_done="SELECT count(*) FROM core.jobs WHERE payload ? 'batch' AND status='succeeded' AND attempt=1"
if ! (wait_sql "$batch_done" 40); then
  sql -c "SELECT id, status, attempt, worker_id, redis_published_at, lease_until FROM core.jobs
    WHERE payload ? 'batch' AND NOT (status='succeeded' AND attempt=1)" >&2
  fail "the 40 batch jobs did not all succeed on their first attempt"
fi
for id in $(sql -c "SELECT id FROM core.jobs WHERE payload ? 'batch'"); do
  [[ $(runs "$id") == 1 ]] || fail "job $id ran $(runs "$id") times"
done

# Idempotency-Key on a route that returns a secret. A key first used on the new pod: a retry on either pod creates no
# second token and returns none; the new pod answers 422.
expires=$(date -u -d '+1 day' +%Y-%m-%dT%H:%M:%SZ)
csrf=$(csrf_for "$new")
# create_token PORT KEY NAME: sets status; the body is in $tmp/token.json.
create_token() {
  status=$(api -o "$tmp/token.json" -w '%{http_code}' -H "Cookie: __Host-session=$session" -H "Origin: $origin" \
    -H "Csrf-Token: $csrf" -H "Idempotency-Key: $2" -H 'Content-Type: application/json' \
    -d "{\"name\":\"$3\",\"permissions\":[],\"expires_at\":\"$expires\"}" \
    "https://127.0.0.1:$1/api/v1/service-accounts/$token_sa/tokens")
}
token_count() { sql -c "SELECT count(*) FROM core.api_tokens WHERE name='$1'"; }
k1=$(sql -c "SELECT gen_random_uuid()")
create_token "$new" "$k1" first-new
[[ $status == 201 ]] && jq -e '.token | length > 0' "$tmp/token.json" >/dev/null || fail "create token: $status"
create_token "$old" "$k1" first-new
[[ $(token_count first-new) == 1 ]] || fail "retry on the old pod created a second token"
[[ $(cat "$tmp/token.json") != *'"token"'* ]] || fail "retry on the old pod returned the token"
create_token "$new" "$k1" first-new
[[ $status == 422 && $(token_count first-new) == 1 ]] || fail "retry on the new pod: $status"
# A key first used on the old pod: a baseline without NoReplayStore (before v1.0.0) drops the key of a secret
# response, so the retry runs the request again; one with it answers 422. Either way the first token is never replayed.
k2=$(sql -c "SELECT gen_random_uuid()")
create_token "$old" "$k2" first-old
[[ $status == 201 ]] || fail "create token on the old pod: $status"
first_token=$(jq -er .token "$tmp/token.json")
create_token "$new" "$k2" first-old
[[ $status == 201 || $status == 422 ]] || fail "retry on the new pod: $status"
[[ $(cat "$tmp/token.json") != *"$first_token"* ]] || fail "retry on the new pod returned the first token"

echo "== image rollback"
stop_server "$old_pid"
stop_server "$new_pid"
start old "$old"
old_pid=$pid
check_group "$old" "$current" current
after=$(create_group "$old" after)
check_group "$old" "$after" after
claim "$old"
claim "$old" "$fresh_runner" "$fresh_token" fresh "$expected_fresh_on_old"
rolled=$(job rolled "$tmp/release-now")
wait_sql "$(job_state "$rolled")" "succeeded 1"
[[ $(sql -c "$schema_version") == "$new_schema" ]] || fail "rollback changed the schema"
stop_server "$old_pid"

echo "== fixture enrollment switch off, legacy claims: separate database and Redis namespace"
sql -c 'CREATE DATABASE webkit_switch_off'
database=webkit_switch_off
redis_db=1
seed_baseline
saved_runners=$(runner_set)
saved_issuance=$(issued_count)
[[ $saved_runners =~ ^${runner}:[0-9]+$ ]] || fail "unexpected baseline runner set: $saved_runners"
start old "$old"
old_pid=$pid
echo "== switch off, before migration"
check_switch_off "$old"
claim "$old"
stop_server "$old_pid"
migrate new
[[ $(sql -c "$schema_version") == "$new_schema" ]] || fail "switch-off upgrade did not reach $new_schema"
start new "$new"
new_pid=$pid
start old "$old"
old_pid=$pid
echo "== switch off, mixed versions"
check_switch_off "$new"
check_switch_off "$old"
claim "$new"
claim "$old"
stop_server "$old_pid"
stop_server "$new_pid"
echo "== switch off, after image rollback"
start old "$old"
old_pid=$pid
check_switch_off "$old"
claim "$old"
[[ $(sql -c "$schema_version") == "$new_schema" ]] || fail "switch-off rollback changed the schema"
stop_server "$old_pid"

echo "== resume on the candidate after closing the $baseline rollback window"
start new "$new"
new_pid=$pid
check_switch_off "$new"
touch "$tmp/enrollment-new"
enroll_fresh "$new"
claim "$new" "$fresh_runner" "$fresh_token" fresh 204
[[ $(issued_count) == "$((saved_issuance + 1))" ]] || fail "expected exactly one successful issuance after resuming"
stop_server "$new_pid"
echo 'Rolling upgrade and image rollback passed'
