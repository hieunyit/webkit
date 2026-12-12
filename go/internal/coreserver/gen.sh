#!/bin/sh
# Generates server.gen.go from api/core.openapi.yaml (oapi-codegen pinned, same version as go/api/coreapi).
# readOnly markers are renamed from a temp copy, as in go/api/coreapi/gen.sh.
set -eu
cd "$(dirname "$0")"
OUT="${1:-server.gen.go}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
sed 's/readOnly: true/x-read-only: true/' ../../../api/core.openapi.yaml > "$TMP/core.openapi.yaml"
go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -config oapi-codegen.yaml -o "$OUT" "$TMP/core.openapi.yaml"
