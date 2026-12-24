#!/usr/bin/env bash
# `make test-ci`: the Go commands of the CI job "Go Unit & Integration Tests" (.github/workflows/ci.yml, test-go),
# so change both together. Needs WEBKIT_TEST_DB (a throw-away database) and WEBKIT_TEST_REDIS. CI also sets
# WEBKIT_TEST_ALLOW_DROP=1, which a database named like a test one does not need. The JSON log and the coverage
# profile are written to /tmp, outside the repository.
set -eo pipefail

: "${WEBKIT_TEST_DB:?set WEBKIT_TEST_DB to a throw-away database}"
: "${WEBKIT_TEST_REDIS:?set WEBKIT_TEST_REDIS}"
export WEBKIT_TEST_REQUIRE_DB=1

log=/tmp/test.json
profile=/tmp/coverage.out

status=0
go test -json -p 1 -count=1 -race -coverpkg=./... -coverprofile="$profile" ./... >"$log" || status=$?
# package results and failures; the complete log is JSON
grep -E '"Output":"(--- FAIL|FAIL|ok |panic:|goleak:)' "$log" | sed 's/.*"Output":"//; s/\\n"}$//; s/\\t/ /g' || true
python3 tools/go-skipcheck.py "$log" --allowlist tools/go-skip-allowlist.txt || status=1
if [ "$status" -ne 0 ]; then
    exit "$status"
fi
python3 tools/go-coverage.py "$profile" 75

# the DX fixture lives under plugins/_dxfix, which ./... skips: name the package
go test -p 1 -count=1 -race ./plugins/_dxfix/backend

# every benchmark runs once
grep -rl --include='*_test.go' '^func Benchmark' go | xargs -n1 dirname | sort -u | sed 's|^|./|' |
    xargs go test -p 1 -run '^$' -bench . -benchtime=1x
