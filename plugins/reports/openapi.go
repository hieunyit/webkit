package reports

import _ "embed"

// OpenAPISpec is plugins/reports/api/reports.openapi.yaml: the backend serves it through module.OpenAPIProvider,
// so it is merged into /api/docs and /api/openapi.json (operations tagged x-plugin: reports).
//
//go:embed api/reports.openapi.yaml
var OpenAPISpec []byte
