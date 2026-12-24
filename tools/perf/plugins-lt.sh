#!/usr/bin/env bash
# Q2 load test with plugins (docs/PERF.md "Q — DBA: Q2"): copies the repo to a temp tree, generates 5 test-only
# plugins with `webkit-plugin new lt1..lt5` there (the real repo, plugins_gen.go and plugins.lock are not touched),
# gives each typical read/write routes (GET /ltN, GET /ltN/{id}, POST /ltN = INSERT + audit in one tx), builds the
# server, creates DB $DB in the Postgres container $PGC, migrates (plugin roles + guards), seeds tools/perf/seed.sql
# + 20k rows per plugin, and writes $OUT/{env.sh,tokens.env,server-lt}. Then:
#   (cd $OUT && . ./env.sh && ./server-lt serve &) ; OUT=$OUT tools/perf/plugins-run.sh <label>
# Env: T (temp tree, default mktemp), OUT (default .orch/q2perf), PGC (default webkit-db-1), PGHOSTPORT (5432),
# DB (webkit_perf_q2; dropped and recreated, must pass perf_guard_db of tools/perf/guard.sh), POOL (manifest limits.db_pool, default 2), HTTP_PORT (28680), OPS_PORT (29690). Needs node + the
# web/node_modules of the repo (yaml package), docker.
set -euo pipefail
R=$(cd "$(dirname "$0")/../.." && pwd)
. "$R/tools/perf/guard.sh"
DB=${DB:-webkit_perf_q2}; perf_guard_db "$DB"   # PRF-07: before anything else; this DB is dropped and recreated
T=${T:-$(mktemp -d)}; OUT=$(mkdir -p "${OUT:-$R/.orch/q2perf}" && cd "${OUT:-$R/.orch/q2perf}" && pwd)
PGC=${PGC:-webkit-db-1}; PGHOSTPORT=${PGHOSTPORT:-5432}; POOL=${POOL:-2}
rsync -a --exclude node_modules --exclude .git --exclude .orch --exclude docs --exclude dist --exclude '*.docx' "$R/" "$T/"
ln -sfn "$R/web/node_modules" "$T/web/node_modules"
for i in 1 2 3 4 5; do (cd "$T" && node tools/webkit-plugin/bin/webkit-plugin.mjs new lt$i >/dev/null); done
for i in 1 2 3 4 5; do
  id=lt$i; d=$T/plugins/$id
  cat > $d/backend/rw.go <<GO
package backend

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/httpx"
)

func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.JSON(w, http.StatusNotFound, map[string]any{"code": "not_found"})
		return
	}
	var it item
	err = m.deps.DB.QueryRow(r.Context(), \`SELECT id::text, name, status, created_at, updated_at FROM $id.$id WHERE id = \$1\`, id).
		Scan(&it.ID, &it.Name, &it.Status, &it.CreatedAt, &it.UpdatedAt)
	if err == pgx.ErrNoRows {
		httpx.JSON(w, http.StatusNotFound, map[string]any{"code": "not_found"})
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, it)
}

func (m *Module) handleCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string \`json:"name"\`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" {
		httpx.JSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "validation_failed"})
		return
	}
	id := uuid.Must(uuid.NewV7())
	err := m.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), \`INSERT INTO $id.$id (id, name) VALUES (\$1, \$2)\`, id, in.Name); err != nil {
			return err
		}
		return m.deps.Audit.InTx(r.Context(), tx, module.AuditEntry{Action: "$id.create", TargetType: "$id", TargetID: id,
			Changes: map[string]any{"name": in.Name, "status": "active"}})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id.String(), "name": in.Name})
}
GO
  sed -i "s#\tr.GET(\"/$id\", m.handleList, module.Require(\"$id:read\"), module.Summary(\"List $id\"))#\tr.GET(\"/$id\", m.handleList, module.Require(\"$id:read\"), module.Summary(\"List $id\"))\n\tr.GET(\"/$id/{id}\", m.handleGet, module.Require(\"$id:read\"), module.Summary(\"Get $id\"))\n\tr.POST(\"/$id\", m.handleCreate, module.Require(\"$id:write\"), module.Summary(\"Create $id\"))#" $d/backend/plugin.go
  v=$(basename "$(ls $d/backend/migrations/*_init.sql | head -1)" | cut -d_ -f1)   # the index migration runs right after init
  cat > $d/backend/migrations/$((v + 1))_lt_index.sql <<SQL
-- +goose Up
CREATE INDEX IF NOT EXISTS ${id}_created_idx ON $id.$id (created_at DESC, id);
-- +goose Down
DROP INDEX IF EXISTS $id.${id}_created_idx;
SQL
  if [ -n "$POOL" ]; then sed -i "s/^  db_pool: .*/  db_pool: $POOL\n  rate_limit: 500/" $d/plugin.yaml; fi
  sed -i 's/^default_enabled: false/default_enabled: true/' $d/plugin.yaml
done

GO="docker run --rm --network host -v $T:/src -w /src -v webkit-gomod:/go/pkg/mod -v webkit-gobuild:/root/.cache/go-build -e GOFLAGS=-buildvcs=false golang:1.26"
$GO sh -c 'go build -o /src/server-lt ./cmd/server && go build -o /src/hashpw ./go/internal/cmd/hashpw'
cp "$T/server-lt" "$T/hashpw" "$OUT/"; cp "$R/webkit.yaml" "$OUT/webkit.yaml"
PSQL="docker exec -i $PGC psql -v ON_ERROR_STOP=1 -U webkit"
docker exec "$PGC" dropdb -U webkit --if-exists --force "$DB"; docker exec "$PGC" createdb -U webkit "$DB"
docker exec "$PGC" psql -U webkit -d "$DB" -qc 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements' || true
k() { echo "1:$(head -c 32 /dev/zero | tr '\0' "$1" | base64)"; }
cat > "$OUT/env.sh" <<EOT
export WEBKIT_DB_URL='postgres://webkit:webkit@127.0.0.1:$PGHOSTPORT/$DB?sslmode=disable'
export WEBKIT_KEYS_PAGE_TOKEN='$(k a)' WEBKIT_KEYS_TOTP='$(k b)' WEBKIT_KEYS_CSRF='$(k c)' WEBKIT_KEYS_SSO_COOKIE='$(k d)'
export WEBKIT_SMTP_URL='smtp://localhost:1025?tls=none' WEBKIT_APP_DEPLOY_ENV=dev WEBKIT_LIMITS_RATE_LIMIT_STORE=postgres
export WEBKIT_POLICIES_MFA_REQUIRED=false WEBKIT_HTTP_ADDR=:${HTTP_PORT:-28680} WEBKIT_SERVER_OPS_ADDR=:${OPS_PORT:-29690} WEBKIT_SERVER_TRUSTED_PROXIES=127.0.0.0/8 WEBKIT_LIMITS_API_PER_MINUTE=1000000
EOT
. "$OUT/env.sh"; (cd "$OUT" && ./server-lt migrate)
TA="wk_$(openssl rand -hex 16)"; TS="wk_$(openssl rand -hex 16)"; PW='Perf-Passw0rd!x1'; H=$("$OUT/hashpw" "$PW")
printf 'TOKEN_ADMIN=%s\nTOKEN_SCOPED=%s\nLOGIN_EMAIL=perf-admin@example.test\nLOGIN_PASSWORD=%s\n' "$TA" "$TS" "$PW" > "$OUT/tokens.env"
$PSQL "$DB" -v pwhash="$H" -v tok_admin="$TA" -v tok_scoped="$TS" < "$R/tools/perf/seed.sql" >/dev/null
for i in 1 2 3 4 5; do
  $PSQL "$DB" -qc "INSERT INTO lt$i.lt$i (id, name, created_at, updated_at) SELECT gen_random_uuid(), 'seed-' || g, now() - make_interval(secs => g), now() FROM generate_series(1, 20000) g; ANALYZE lt$i.lt$i;"
done
$PSQL "$DB" -qc "UPDATE core.api_tokens SET permissions = permissions || ARRAY['lt1:read','lt1:write','lt2:read','lt2:write','lt3:read','lt3:write','lt4:read','lt4:write','lt5:read','lt5:write'] WHERE name = 'perf-admin'"
echo "tree $T, server $OUT/server-lt, DB $DB seeded; start: (cd $OUT && . ./env.sh && ./server-lt serve &)"
