package api

import _ "embed"

// CoreSpec is the core OpenAPI document (served behind login at /api/docs).
//
//go:embed core.openapi.yaml
var CoreSpec []byte
