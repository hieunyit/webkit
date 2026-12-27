# Dataset báo cáo

Dataset đưa số liệu **đã gộp** ra dashboard và cho plugin khác, qua allowlist chỉ số, chiều và bộ lọc. Không dùng để trả dòng thô.

## Phục vụ dataset

```yaml
capabilities:
  datasets: [inventory.resources]
```

```go
type DatasetProvider interface {
	Dataset() module.DatasetSpec
	Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error)
}
// đăng ký: module.Extensions{Datasets: []module.DatasetProvider{resourcesDataset{m}}}
```

`DatasetSpec`: `ID` là `<module>.<tên>`; `Title` vi và en; `Metrics` (`count`, `count_distinct`, `sum`, `avg`, `min`, `max`); `Dimensions`; `Filters` (toán tử mặc định `eq,ne,in`, thêm `gte,lte`); `Permissions` (ít nhất một); `Scoped`; `TimeDimension`, `DefaultDays` 30, `MaxDays` 731; `MaxRows` mặc định 1000, trần 10000; `Timeout` mặc định 5s, trần 15s; `DrillDown`. Spec sai thì plugin bị đánh dấu failed.

`platform/dataset` dựng SQL an toàn từ spec:

```go
return dataset.Run(ctx, m.pool, spec, q, dataset.Source{
	From:    "inventory.resources r",
	Columns: map[string]string{"kind": "r.kind"},
	Metrics: map[string]string{"count": "count(*)"},
	Time:    "r.created_at", // bắt buộc khi có TimeDimension
	Where:   []string{...}, // lọc scope của người xem
	Args:    []any{...},
})
```

Core kiểm quyền của người xem và allowlist trước khi gọi `Query`. Dataset `Scoped` thì provider phải tự thu hẹp theo `Authz.ScopeFilter`. Ví dụ: `resourcesDataset` trong [`ext.go`](../../../plugins/inventory/backend/ext.go). Khoảng thời gian là nửa mở `[From, To)`.

## Đọc dataset

```yaml
capabilities:
  datasets_read: [core.jobs, "inventory.*"]
```

```go
res, err := d.Datasets.Query(ctx, "core.jobs", module.DatasetQuery{Metrics: []string{"count"}, GroupBy: []string{"state"}})
```

`datasets_read` nhận id chính xác, `<module>.*` hoặc `*`. Dataset core: `core.users_by_status`, `core.logins_daily`, `core.audit_daily`, `core.jobs`, `core.plugins` ([catalog](../../../contracts/core-api/catalog.yaml)). `Deps.Datasets` nil khi ứng dụng không có reporting.

HTTP: `GET /datasets`, `POST /datasets/{dataset_id}:query`. Tối đa 20 bộ lọc, 100 giá trị mỗi bộ.

## Lỗi

| Tình huống | Lỗi, HTTP |
|---|---|
| Không có hoặc không được thấy | `ErrNotFound`, 404 |
| Thiếu quyền | `*PermissionError`, 403 |
| Metric, chiều, filter, khoảng ngày sai | `*DatasetQueryError`, 422 |

`logical_capabilities` (`reporting.*`) trong catalog là thử nghiệm và không khai được trong `plugin.yaml`; xem bằng `node tools/webkit-plugin/bin/webkit-plugin.mjs capabilities describe reporting.audit.aggregate`. Số liệu audit: `GET /audit-events` nhận `occurred_after` và `occurred_until` (loại trừ), không đi cùng `occurred_before` (bao gồm).

## Test

`moduletest` có fake `Datasets`: id ngoài `datasets_read` trả `ErrNotFound`. Test provider bằng PostgreSQL ([`reporting_dataset_test.go`](../../../plugins/inventory/backend/reporting_dataset_test.go)): người chỉ có một scope không thấy số của scope khác.

## Sai lầm hay gặp

- Chiều có giá trị là PII (email, tên).
- Bỏ lọc scope trong `Query`.
- Xuất dòng chi tiết qua dataset; dùng [export CSV](extensions.md).

## Nguồn

[`dataset.go`](../../../go/module/dataset.go), [`platform/dataset`](../../../go/platform/dataset), [hướng dẫn báo cáo](../../en/guides/reporting.md), [ví dụ](../examples/reporting.md).
