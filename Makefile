GO_IMG ?= golang:1.27
# host network lets tests reach Postgres/Redis published on localhost (compose). Docker Desktop (macOS/Windows):
# pass DOCKER_NET= and use host.docker.internal instead of localhost in WEBKIT_TEST_DB.
DOCKER_NET ?= --network host
# packages for `make test`, e.g. PKG=./go/module/...
PKG ?= ./...
DOCKER_GO = docker run --rm $(DOCKER_NET) -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e WEBKIT_TEST_DB -e WEBKIT_TEST_DB_URL -e WEBKIT_TEST_ALLOW_DROP -e WEBKIT_TEST_REQUIRE_DB -e WEBKIT_TEST_REDIS $(GO_IMG)

.PHONY: build test lint tidy db
build: ; $(DOCKER_GO) sh -c 'go build ./... && go vet ./...'
# packages share one database, so they run one at a time when WEBKIT_TEST_DB is set
test: ; $(DOCKER_GO) go test $(if $(or $(WEBKIT_TEST_DB),$(WEBKIT_TEST_DB_URL)),-p 1) $(PKG)
lint: ; $(DOCKER_GO) sh -c 'find . -type d \( -name .git -o -name .orch -o -name node_modules \) -prune -o -name "*.go" -print0 | xargs -0 gofmt -l | tee /dev/stderr | (! read -r _) && go vet ./...' && $(MAKE) golangci
# the Go commands of the CI test job (tools/ci/test-go.sh); needs WEBKIT_TEST_DB and WEBKIT_TEST_REDIS
.PHONY: test-ci
test-ci: ; $(DOCKER_GO) bash tools/ci/test-go.sh
# golangci-lint v2 pinned, built with the repo's Go (the official image can lag behind the Go release); config: .golangci.yml
GOLANGCI_VERSION ?= v2.16.0
.PHONY: golangci
golangci: ; docker run --rm $(DOCKER_NET) -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false $(GO_IMG) sh -c 'go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) && golangci-lint run'
tidy: ; $(DOCKER_GO) go mod tidy
db: ; docker compose up -d db

# Local development in one command: `make dev` writes .env.dev if it is missing (random local keys; a name docker
# compose does not read), starts Postgres, Redis and Mailpit, migrates, then runs the API (:8080, Go in Docker) and
# the Vite dev server (:5173, /api proxied). Open http://localhost:5173. First admin: `make admin EMAIL=you@example.com` prints the invitation link (the mail is
# also in Mailpit, http://localhost:8025). Each step is also its own target.
DEV_GO = docker run --rm $(DOCKER_NET) --env-file .env.dev -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false $(GO_IMG)
.PHONY: dev env dev-services migrate admin dev-server dev-web
dev: .env.dev dev-services migrate
	@trap 'kill 0' INT TERM EXIT; $(MAKE) --no-print-directory dev-server & $(MAKE) --no-print-directory dev-web & wait
# .env.dev holds random local keys for this machine only: git ignores it; never reuse it for a deployment.
env: .env.dev
.env.dev:
	@umask 077; key() { printf '1:%s' "$$(openssl rand -base64 32)"; }; { \
		echo "WEBKIT_APP_DEPLOY_ENV=dev"; \
		echo "WEBKIT_APP_BASE_URL=http://localhost:5173"; \
		echo "WEBKIT_DB_URL=postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable"; \
		echo "WEBKIT_REDIS_URL=redis://localhost:6379/0"; \
		echo "WEBKIT_SMTP_URL=smtp://localhost:1025?tls=none"; \
		echo "WEBKIT_KEYS_PAGE_TOKEN=$$(openssl rand -base64 32)"; \
		echo "WEBKIT_KEYS_TOTP=$$(key)"; echo "WEBKIT_KEYS_CSRF=$$(key)"; echo "WEBKIT_KEYS_SSO_COOKIE=$$(key)"; \
		echo "WEBKIT_KEYS_AUDIT_HMAC=$$(openssl rand -hex 32)"; } > .env.dev
	@echo "wrote .env.dev (local keys, not for a deployment)"
dev-services: ; docker compose up -d --wait db redis mailpit
migrate: .env.dev ; $(DEV_GO) go run ./cmd/server migrate
admin: .env.dev
	@test -n "$(EMAIL)" || { echo "usage: make admin EMAIL=you@example.com"; exit 1; }
	$(DEV_GO) go run ./cmd/server create-admin "$(EMAIL)" "Admin"
dev-server: .env.dev ; $(DEV_GO) go run ./cmd/server serve
dev-web:
	cd web && { test -d node_modules || npm ci; } && { test -d packages/webkit-ui/dist || npm run build:libs; } && npm run dev -w @hieunyit/webkit-demo

# Go models (go/api/coreapi) and server types (go/internal/coreserver: chi + strict-server interfaces, not wired to
# the handlers; DECISIONS N3) generated from api/core.openapi.yaml (oapi-codegen pinned in the gen.sh scripts).
.PHONY: gen-api check-gen-api
gen-api: ; $(DOCKER_GO) sh -c 'cd go/api/coreapi && go generate ./... && cd ../../internal/coreserver && go generate ./...'
check-gen-api: ; $(DOCKER_GO) sh -c 'set -e; (cd go/api/coreapi && sh gen.sh /tmp/models.check.go && (diff -q models.gen.go /tmp/models.check.go || { echo "go/api/coreapi/models.gen.go is stale: run make gen-api" >&2; exit 1; })) && (cd go/internal/coreserver && sh gen.sh /tmp/server.check.go && (diff -q server.gen.go /tmp/server.check.go || { echo "go/internal/coreserver/server.gen.go is stale: run make gen-api" >&2; exit 1; }))'

# core_api contract (contracts/core-api/catalog.yaml, plan v2 §3.2). core-api-gen regenerates compatibility.yaml, the
# core_read enum of tools/webkit-plugin/plugin.schema.json and the table in docs/en/guides/plugin-isolation.md (refuses a
# breaking change unless WEBKIT_CORE_API_ALLOW_BREAKING=1); core-api-check is the drift check (also run by go test ./...);
# core-api-compat BASE=<git ref> checks the catalog against the compatibility snapshot of BASE.
.PHONY: core-api-gen core-api-check core-api-compat
core-api-gen: ; docker run --rm $(DOCKER_NET) --user $$(id -u):$$(id -g) -e HOME=/tmp -e GOCACHE=/tmp/gocache -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e WEBKIT_TEST_DB -e WEBKIT_TEST_REDIS $(GO_IMG) sh -c 'WEBKIT_CORE_API_UPDATE=1 WEBKIT_CORE_API_ALLOW_BREAKING=$(WEBKIT_CORE_API_ALLOW_BREAKING) go test -count=1 -run TestCoreAPIGeneratedFiles ./contracts/core-api'
core-api-check: ; $(DOCKER_GO) go test -count=1 ./contracts/core-api
core-api-compat: ; git show $(BASE):contracts/core-api/compatibility.yaml > .core-api-base.yaml && $(DOCKER_GO) sh -c 'WEBKIT_CORE_API_BASE_SNAPSHOT=/src/.core-api-base.yaml go test -count=1 -run TestCoreAPICompatibleWithBase -v ./contracts/core-api'; s=$$?; rm -f .core-api-base.yaml; exit $$s

# Signature snapshot of the public Go packages (go/internal/apisurface/testdata/api, ARC-03). go test ./... fails when
# it is stale; CI (api-breaking) refuses incompatible changes of it (tools/apisurface/classify.mjs).
.PHONY: api-surface-update release-check
api-surface-update: ; docker run --rm --user $$(id -u):$$(id -g) -e HOME=/tmp -e GOCACHE=/tmp/gocache -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false -e WEBKIT_API_UPDATE=1 $(GO_IMG) go test -count=1 -run TestAPISurface ./go/internal/apisurface
# ARC-08: release-consistency gate. `make release-check TAG=vX.Y.Z` checks the tree a tag would publish.
release-check: ; node --test tools/release/*.test.mjs && node tools/release/check-release-state.mjs $(if $(TAG),--tag $(TAG),--pr)

# DOCP-13: internal links and #anchors of the tracked Markdown files; no internal IDs in reader-facing docs (CI lint job).
.PHONY: docs-check
docs-check: ; node --test tools/docs-check/docs-check.test.mjs && node tools/docs-check/docs-check.mjs

# Config reference docs/en/reference/config.md, generated from go/platform/config/keys.go (DOCP-04). go test ./... fails
# when it is stale.
.PHONY: gen-config-docs check-gen-config-docs
gen-config-docs: ; docker run --rm --user $$(id -u):$$(id -g) -e HOME=/tmp -e GOCACHE=/tmp/gocache -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false -e WEBKIT_CONFIG_DOC_UPDATE=1 $(GO_IMG) go test -count=1 -run TestConfigReferenceUpToDate ./go/platform/config
check-gen-config-docs: ; $(DOCKER_GO) go test -count=1 -run TestConfigReferenceUpToDate ./go/platform/config

# PrometheusRule: render the chart, promtool check rules + unit tests (deploy/helm/webkit/tests/prometheusrule.test.yaml).
# helm runs from the pinned alpine/helm image unless HELM is set (e.g. HELM=helm); promtool from PATH or the official Prometheus GHCR image (pinned in the script).
HELM_IMG ?= alpine/helm:3.16.3@sha256:ed9dfc49d43d034df3f9880eb777caf0183e5156508672478b80412c63f3db4f
HELM ?= docker run --rm -v $(PWD)/deploy/helm:$(PWD)/deploy/helm:ro $(HELM_IMG)
.PHONY: promtool
promtool: ; HELM='$(HELM)' deploy/helm/promtool.sh

# Plugins (tools/webkit-plugin, docs/en/guides/plugins.md). plugin-sync regenerates cmd/server/plugins_gen.go,
# web/apps/*/src/plugins_gen.ts, workspaces, Tailwind globs, plugin API types, plugins.lock and plugins.capabilities.json.
# plugin-check is the CI gate (manifests/generated/lock, SQL, go/analysis, go vet+gosec+govulncheck in $(GO_IMG),
# ESLint, npm audit, licenses, capability diff vs PLUGIN_BASE, SBOM in dist/). PLUGIN_CHECK_ARGS e.g. --skip audit.
PLUGIN_CLI = node tools/webkit-plugin/bin/webkit-plugin.mjs
.PHONY: plugin-sync plugin-check plugin-preflight plugin-test
plugin-sync: ; $(PLUGIN_CLI) sync
plugin-check: ; WEBKIT_GO_IMAGE=$(GO_IMG) $(PLUGIN_CLI) check $(if $(PLUGIN_BASE),--base $(PLUGIN_BASE)) $(PLUGIN_CHECK_ARGS)
plugin-preflight: ; $(PLUGIN_CLI) check --only generated && cd web && npm run check:api && npm run check:i18n && if test -f apps/demo/dist/index.html; then npm run check:budget; else echo 'SKIP check:budget: run npm run build first to create apps/demo/dist'; fi
plugin-test:
	@test -d tools/webkit-plugin/node_modules || npm ci --prefix tools/webkit-plugin --ignore-scripts
	@test -d web/node_modules || { cd web && npm ci; } # some CLI tests run ESLint and tsc from the web workspace
	node --test tools/webkit-plugin/test/*.test.mjs && docker run --rm -v "$(PWD)":/src -w /src/tools/webkit-plugin/analyzer -v webkit-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false $(GO_IMG) sh -c 'go vet ./... && go test -count=1 ./...'
