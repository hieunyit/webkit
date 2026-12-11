GO_IMG ?= golang:1.26
DOCKER_GO = docker run --rm -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e WEBKIT_TEST_DB $(GO_IMG)

.PHONY: build test lint tidy db
build: ; $(DOCKER_GO) sh -c 'go build ./... && go vet ./...'
test: ; $(DOCKER_GO) go test ./...
lint: ; $(DOCKER_GO) sh -c 'gofmt -l . | tee /dev/stderr | (! read) && go vet ./...' && $(MAKE) golangci
# golangci-lint v2 pinned, built with the repo's Go (the official image lags behind go 1.26); config: .golangci.yml
GOLANGCI_VERSION ?= v2.6.2
.PHONY: golangci
golangci: ; docker run --rm -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false $(GO_IMG) sh -c 'go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) && golangci-lint run'
tidy: ; $(DOCKER_GO) go mod tidy
db: ; docker compose up -d db

# Go models generated from api/core.openapi.yaml (oapi-codegen pinned in go/api/coreapi/doc.go).
.PHONY: gen-api check-gen-api
gen-api: ; $(DOCKER_GO) sh -c 'cd go/api/coreapi && go generate ./...'
check-gen-api: ; $(DOCKER_GO) sh -c 'cd go/api/coreapi && sh gen.sh /tmp/models.check.go && diff -q models.gen.go /tmp/models.check.go || (echo "go/api/coreapi/models.gen.go is stale: run make gen-api" >&2; exit 1)'
