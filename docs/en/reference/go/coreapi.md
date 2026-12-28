# `go/api/coreapi`

Tier: stable. Source: [models.gen.go](../../../../go/api/coreapi/models.gen.go), generated from [core.openapi.yaml](../../../../api/core.openapi.yaml). Example: [example_test.go](../../../../go/api/coreapi/example_test.go).

Go models (types only, no client or handlers) of the core API. Use them to write a Go client or a test that calls core endpoints.

- Regenerate: `make gen-api`. CI fails when the file is stale. Do not edit it by hand.
- Optional fields are pointers. A request body has the type `<Operation>JSONRequestBody`, parameters have `<Operation>Params`.

```go
var p coreapi.Problem
if err := json.Unmarshal(body, &p); err != nil {
	return err
}
// p.Code, *p.Count, *p.Max ...
```

To check the contract while tests run, use [testkit/contract](testkit.md#contract).
