#!/usr/bin/env bash
# Generates a CRUD plugin with custom fields (`webkit-plugin new --crud --fields`) in this checkout and runs on it the
# gates a real plugin meets: gofmt, Spectral, go vet, its own tests on Postgres (contract-checked), `webkit-plugin
# check` and the web typecheck. A template change that breaks a generated plugin fails here, not in a user's repo.
#
# Needs: Go, Node with web/ installed (npm ci), WEBKIT_TEST_DB (an empty database). Changes the working tree: run it
# in CI or in a scratch worktree.
set -euo pipefail
cd "$(dirname "$0")/../../.."
id=${PLUGIN_ID:-scaffold_probe}
: "${WEBKIT_TEST_DB:?set WEBKIT_TEST_DB to an empty Postgres database}"

node tools/webkit-plugin/bin/webkit-plugin.mjs new "$id" --name "Phiếu thử" --crud --fields tools/webkit-plugin/test/fixtures/crud-fields.json
# PR-12: the profile variant (owner names through the Directory SDK, capabilities.use: [iam.directory])
node tools/webkit-plugin/bin/webkit-plugin.mjs new "${id}_dir" --crud --profile internal
(cd web && npm install --no-audit --no-fund --ignore-scripts >/dev/null) # adds the plugin workspace to the lockfile

echo "== fast preflight on freshly generated sources"
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight "$id" --fast
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight "${id}_dir" --fast

echo "== gofmt"
unformatted=$(gofmt -l "plugins/$id" "plugins/${id}_dir")
if [ -n "$unformatted" ]; then echo "not gofmt-clean: $unformatted"; gofmt -d "plugins/$id" "plugins/${id}_dir"; exit 1; fi

echo "== Spectral"
npx --yes @stoplight/spectral-cli lint --ruleset api/.spectral.yaml "plugins/$id/api/$id.openapi.yaml" "plugins/${id}_dir/api/${id}_dir.openapi.yaml"

echo "== go vet + tests (Postgres, responses checked against the plugin spec)"
go vet "./plugins/$id/..." "./plugins/${id}_dir/..."
WEBKIT_TEST_DB_URL=$WEBKIT_TEST_DB go test -count=1 -p 1 "./plugins/$id/..." "./plugins/${id}_dir/..."
go build -o /dev/null ./cmd/server

echo "== webkit-plugin check"
node tools/webkit-plugin/bin/webkit-plugin.mjs check --go local

echo "== web typecheck (the demo app imports every plugin)"
(cd web && npm run build:libs >/dev/null && cd apps/demo && npx tsc --noEmit -p .)
echo "== webkit-plugin doctor"
node tools/webkit-plugin/bin/webkit-plugin.mjs doctor "${id}_dir"
echo "generated CRUD plugins $id, ${id}_dir: all gates passed"
