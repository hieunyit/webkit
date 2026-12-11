#!/bin/sh
# Generates models.gen.go from api/core.openapi.yaml (oapi-codegen pinned). readOnly markers are renamed from a temp copy:
# oapi-codegen makes readOnly properties optional, but here the models describe server RESPONSES where they are required.
set -eu
cd "$(dirname "$0")"
OUT="${1:-models.gen.go}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
sed 's/readOnly: true/x-read-only: true/' ../../../api/core.openapi.yaml > "$TMP/core.openapi.yaml"
go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -config oapi-codegen.yaml -o "$OUT" "$TMP/core.openapi.yaml"
