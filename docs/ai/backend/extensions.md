# Extensions: search, ownership, dữ liệu cá nhân, import, export, service

`Extensions()` trả về các móc tuỳ chọn để module tham gia tính năng chung của core. Chỉ điền cái cần dùng. Ví dụ đủ: [`ext.go` của inventory](../../../plugins/inventory/backend/ext.go).

| Field | Tính năng | Capability của plugin |
|---|---|---|
| `Search` | Ctrl+K, `GET /search` | `search` |
| `Ownership` | chuyển quyền sở hữu trước khi khoá user | |
| `Scope` | loại scope cho role binding | |
| `ImportKinds`, `ExportKinds` | `/imports`, `/exports` CSV | `csv_exports` (mã kind) |
| `Notifications` | [thông báo](notifications.md) | `notify` |
| `SavedFilters` | bộ lọc đã lưu | `saved_filters` |
| `PersonalData`, `Anonymize` | DSAR và ẩn danh hoá | `personal_data` |
| `OrphanCollectors` | dọn [tệp](storage.md) mồ côi | `storage` |
| `Datasets` | [báo cáo](datasets.md) | `datasets` |
| `MCPTools` | công cụ cho MCP | `mcp_tools` |

## Search

```go
type SearchProvider interface {
	Kind() string
	Label() module.I18n
	Search(ctx context.Context, q string, limit int) ([]module.SearchHit, error)
}
type ScopedSearchProvider interface {
	module.SearchProvider
	SearchIn(ctx context.Context, q module.SearchQuery) ([]module.SearchHit, error)
}
type SearchHit struct{ ID uuid.UUID; Title, Subtitle, Link string; Score float64 }
```

Provider **tự lọc quyền** bằng `Authz.ScopeFilter`. Escape `%`, `_`, `\` trước `ILIKE`. Khi có `scope=`, chỉ provider có `SearchIn` được gọi.

## Ownership và dữ liệu cá nhân

```go
type OwnershipProvider interface {
	Kind() string
	CountOwned(ctx context.Context, userID uuid.UUID) (int, error)
	Transfer(ctx context.Context, tx pgx.Tx, from, to uuid.UUID) (int, error) // audit từng dòng trong tx
}
type PersonalDataProvider interface {
	Kind() string
	ExportPersonalData(ctx context.Context, userID uuid.UUID) (any, error)
}
type AnonymizeProvider interface {
	Kind() string
	AnonymizeUser(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error // idempotent
}
```

`ExportPersonalData` chỉ trả dữ liệu của chính người đó. Với plugin, `AnonymizeUser` chạy trong job trên pool của plugin và được thử lại đến khi thành công, kể cả khi plugin bị tắt. Lưu id người dùng thay vì tên, email thì thường không cần `Anonymize`.

## Export

```go
type ExportKind interface {
	Code() string
	Permission() string
	Columns() []module.ColumnDef // module.Column(key, vi, en)
	Write(ctx context.Context, params map[string]any, emit func([]string) error) error
}
```

`Write` stream từng dòng và lọc theo scope của người xuất.

## Import

Dùng `crud.ImportKind` cho kiểu "khoá tự nhiên, tạo hoặc cập nhật":

```go
crud.ImportKind(crud.ImportSpec[Resource]{
	Code: "resources", Permission: "resource:write", KeyColumn: "name",
	ExistsMessage: "A resource with this name already exists",
	Columns: []module.ColumnDef{module.Column("name", "Tên", "Name")},
	Parse:  m.parseRow, // (ctx, req module.ImportRequest, row) (T, lỗi theo cột)
	Find:   findByName, // (ctx, tx, next) (cur, có không, error); tx nil lúc preview
	Merge:  merge,      // (cur, next) (gộp, lỗi theo cột)
	Insert: insert,     // ghi và m.deps.Record(ctx, tx, change)
	Update: update,
})
```

Mode `create_only` hoặc `upsert`. Lỗi của dòng hiện theo cột ở bản preview. Chi tiết: [hướng dẫn](../../vi/guides/module-authoring.md#importkindv2-mode-scope-params).

Ô CSV bắt đầu bằng ký tự công thức do framework xử lý khi xuất; đừng tự ghép CSV.

## Service giữa module

```go
func (m *Billing) Provides() []module.ServiceDef {
	return []module.ServiceDef{module.ProvideService[Invoices]("billing.invoices", func() Invoices { return m.svc })}
}
func (m *CRM) Requires() []string { return []string{"billing.invoices"} }
inv := module.MustService[Invoices](m.deps.Services, "billing.invoices")
```

Plugin khai `provides_services` và `requires_services`. Resolve trong handler, job, không trong `Init` (`ErrServicesNotReady`). Service không kiểm quyền thay người gọi: phía gọi authorize trước. Service chạy trong cùng tiến trình; chỉ đọc bảng của plugin khác qua service hoặc view export ([Vòng đời](plugin-lifecycle.md#phụ-thuộc-giữa-plugin)).

## Lỗi

Đăng ký extension mà thiếu capability tương ứng: plugin bị đánh dấu `failed` (vi phạm capability). Import/export thiếu quyền: 403.

## Test

[`module_extensions_test.go`](../../../plugins/inventory/backend/module_extensions_test.go). Luôn test search/export với người chỉ có một scope.

## Nguồn

[`ext.go`](../../../go/module/ext.go), [`platform/crud`](../../../go/platform/crud), [service registry](../../vi/guides/module-authoring.md#gọi-đồng-bộ-giữa-các-module-service-registry).
