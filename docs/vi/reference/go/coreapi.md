# `go/api/coreapi`

Tier: stable. Nguồn: [models.gen.go](../../../../go/api/coreapi/models.gen.go), sinh từ [core.openapi.yaml](../../../../api/core.openapi.yaml). Ví dụ: [example_test.go](../../../../go/api/coreapi/example_test.go).

Model Go (chỉ kiểu, không có client hay handler) của API lõi. Dùng khi viết client Go hoặc test gọi endpoint lõi.

- Sinh lại: `make gen-api`. CI đỏ khi file cũ. Đừng sửa tay.
- Trường tuỳ chọn là con trỏ. Body request có kiểu `<Operation>JSONRequestBody`, tham số có `<Operation>Params`.

```go
var p coreapi.Problem
if err := json.Unmarshal(body, &p); err != nil {
	return err
}
// p.Code, *p.Count, *p.Max ...
```

Kiểm hợp đồng lúc chạy test bằng [testkit/contract](testkit.md#contract).
