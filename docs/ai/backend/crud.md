# CRUD và phân trang

Dùng trang này khi plugin hoặc module có bảng riêng và cần list, get, create, update, delete. Bản mẫu đầy đủ là [`plugins/inventory`](../../../plugins/inventory/backend/handlers.go). Chọn route và lỗi: [Route, validate và lỗi](routes-and-errors.md). Thao tác hàng loạt: [Batch và Idempotency](batch-and-idempotency.md).

## Thứ tự làm

1. Khai capability trong `plugin.yaml`.
2. Viết [migration](database.md) và query sqlc.
3. Khai `Routes`, mỗi route một [cổng quyền](routes-and-errors.md).
4. Ghi qua `module.Write`: dữ liệu, [audit](audit.md), [event](events.md) cùng một tx.

Route mẫu: [`module.go`](../../../plugins/inventory/backend/module.go). List dùng `Require` + `AnyScope`, create dùng `ScopeFromBody`, route theo id dùng `Scoped`, PATCH thêm `MergePatch()` và `RequireIfMatch()`.

## Danh sách: `platform/pagination` và `platform/query`

Khai allowlist cột một lần. Client chỉ lọc và sắp xếp được theo cột đã khai.

```go
var listSchema = query.Schema{
	Fields: map[string]query.FieldSpec{
		"status":     {Column: "r.status", Kind: query.KindString, Enum: []string{"active", "archived"}},
		"created_at": {Column: "r.created_at", Kind: query.KindTime, TimeCol: true},
	},
	SearchColumns: []string{"r.name"},
	SortFields:    map[string]string{"name": "r.name", "created_at": "r.created_at", "id": "r.id"},
	DefaultSort:   []query.SortTerm{{Field: "created_at", Column: "r.created_at", Desc: true}},
	IDColumn:      "r.id",
}

func (m *InventoryModule) handleList(w http.ResponseWriter, r *http.Request) {
	pagination.ServeList(w, r, m.deps.Pages, listSchema, pagination.ListSource[Resource]{
		Prepare: func(ctx context.Context, l *pagination.List) error {
			set, err := m.deps.Authz.ScopeFilter(ctx, "resource:read", scopeKind)
			l.AndScope(set, "r.scope_id") // lọc quyền ngay trong SQL
			return err
		},
		Fetch: m.queryResources, // func(ctx, where string, args []any, orderBy string, limit int) ([]Resource, error)
		Count: m.countResources, // func(ctx, where string, args []any) (int64, error)
	})
}
```

`Fetch` ghép `where`, `orderBy`, `limit` vào SQL cố định của bạn, mọi giá trị đi qua `args`. `ListSource` còn có `Key`, `Expand` và `Fields` (allowlist của `?fields=`). Sort key tự đọc từ tag `db`/`json` của struct.

Tham số client gửi được:

| Tham số | Nghĩa |
|---|---|
| `page_size`, `page_token` | mặc định 50, tối đa 200; lớn hơn thì bị kẹp, nhỏ hơn 1 hoặc không phải số là 400 |
| `include_total`, `include_hidden_count` | thêm `total_size`, `hidden_count` |
| `<field>=a,b` | lọc theo một trong các giá trị |
| `<field>_after` (>=), `<field>_before` (<) | cột thời gian, RFC3339 |
| `q` | tìm trên `SearchColumns`, tối thiểu 2 ký tự |
| `label=k:v` | khi có `LabelColumn` |
| `scope=<module>.<type>:<uuid>` | khi có `ScopeSQL` |
| `order_by=-updated_at,name` | chỉ cột trong `SortFields` |
| `expand`, `fields` | theo `ListSource` |

Response là `{"items":[...],"next_page_token":"...","total_size":N,"hidden_count":N}`. Tham số lạ, token bị sửa hoặc token của bộ lọc khác: 400 `invalid_request`.

Cột sort phải `NOT NULL`, và cần index khớp `(sort cột, id)`. Dữ liệu không nằm trong SQL thì dùng `pagination.WriteSlice`.

Một đối tượng dùng `pagination.ServeOne`.

## Tạo

```go
res, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
	return m.insert(r.Context(), tx, ...)
})
```

Trả 201 kèm `Location: /api/v1/resources/{id}` và `ETag`. Trùng unique: `apierr.AlreadyExists(id)` (409). Đọc id đang trùng trên pool, không trên tx vừa lỗi.

## Cập nhật: `platform/crud`

`crud.Rows` khoá dòng, kiểm `If-Match`, sửa bản sao và chỉ ghi khi có thay đổi.

```go
func (m *InventoryModule) rows() crud.Rows[Resource] {
	return crud.Rows[Resource]{Store: m.store, Version: func(r Resource) int64 { return r.Version },
		Lock: func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Resource, error) {
			row, err := m.q.WithTx(tx).GetResourceForUpdate(ctx, id) // SELECT ... FOR UPDATE
			return Resource{InventoryResource: row}, db.NotFound(err)
		}}
}

var patch struct { // chỉ các field được sửa
	Name   *string            `json:"name" validate:"trim,runes=1..120"`
	Labels map[string]*string `json:"labels" validate:"labels"`
}
if err := validate.DecodeMergePatch(r, &patch); err != nil { httpx.Fail(w, r, err); return }
res, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
	res, diff, err := m.rows().Update(r, tx, id, func(next *Resource) error { return crud.Apply(next, &patch) })
	return res, change("update", res, "", diff), err // change trả nil khi diff nil
})
```

- `Update` trả 428 khi thiếu `If-Match`, 412 `etag_mismatch` khi version cũ, 404 khi không có dòng. `diff == nil` nghĩa là không ghi, không tăng version, không audit.
- `Preview` chạy cùng kiểm tra nhưng không ghi (dry-run). `Apply(ctx, tx, cur, edit, fields...)` dùng khi không có request (import, job).
- `crud.Apply(dst, patch)` chép field `*V` khác nil; `map[string]*V` gộp vào map (null xoá key). JSON `null` không xoá được field `*V`.
- `Store` phải `WHERE id = ... AND version = ...`; không có dòng thì trả `apierr.ETagMismatch()`.
- Đặt tag `json:"-"` cho field không được vào audit.

`etag.Set(w, version)` ghi `ETag: "vN"`. GET dùng `etag.CheckIfNoneMatch(w, r, version)` để trả 304.

## Lỗi

401, 403, 409 `already_exists`, 412 `etag_mismatch`, 415, 422 `validation_failed`, 428. Bảng đầy đủ: [Route, validate và lỗi](routes-and-errors.md#lỗi-platformerrors-import-tên-apierr).

## Sai lầm hay gặp

- Lọc quyền sau khi phân trang (trang thiếu dòng), hoặc dùng `AnyScope` mà quên `ScopeFilter`.
- Ghép chuỗi người dùng vào SQL.
- Gọi HTTP hay gửi mail trong transaction: dùng [job](jobs.md).

## Test

Xem [Test backend](testing.md). Tối thiểu: tạo, sửa với `ETag` cũ (412), thiếu quyền (403), lọc theo scope, audit đúng một dòng mỗi lần ghi. Ví dụ: [`module_test.go`](../../../plugins/inventory/backend/module_test.go).

## Nguồn

[`crud.go`](../../../go/platform/crud/crud.go), [`pagination`](../../../go/platform/pagination), [`query`](../../../go/platform/query), [`etag`](../../../go/platform/etag), [ví dụ từ generator](../examples/simple-crud.md).
