package inventory

import _ "embed"

// OpenAPISpec is plugins/inventory/api/inventory.openapi.yaml: the backend serves it through module.OpenAPIProvider,
// so it is merged into /api/docs and /api/openapi.json (operations tagged x-plugin: inventory).
//
//go:embed api/inventory.openapi.yaml
var OpenAPISpec []byte
