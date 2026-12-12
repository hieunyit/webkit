package module

// OpenAPIProvider is the optional interface a business module implements to contribute its OpenAPI 3.1 document
// (YAML or JSON, usually the go:embed of api/<module>.openapi.yaml) to the merged reference served at /api/docs and
// /api/openapi.json (spec 10.1: "spec lõi và module gộp thành một trang tại /api/docs").
//
// Rules applied by the merge:
//   - $ref into the core spec (any relative file ref ending in "core.openapi.yaml#...") is rewritten to the merged
//     document's own components, so modules reuse Problem, Page, UserRef... instead of redefining them.
//   - the module's own components are namespaced "<module>.<Name>" (e.g. inventory.Resource) and its local
//     "#/components/..." refs are rewritten accordingly, so two modules may both declare "Item".
//   - paths are prefixed by the module mount: servers[0].url of the module minus the core base "/api/v1"
//     (no servers, or "/api/v1", means no prefix).
//   - a path+method already served by the core or another module, a duplicate operationId, a $ref to any other
//     external file and a dangling $ref are errors; the server refuses to start.
type OpenAPIProvider interface {
	OpenAPI() []byte
}
