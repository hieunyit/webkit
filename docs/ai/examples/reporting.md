# Báo cáo: dataset và widget

Ví dụ nối tiếp plugin `tickets` của [CRUD](simple-crud.md) và [phê duyệt](approval.md): đếm phiếu theo trạng thái. Mã dưới đã chạy trên một plugin sinh bằng generator. Mẫu có scope theo khách hàng: [provider của Inventory](../../../plugins/inventory/backend/ext.go).

Dataset được kiểm quyền cho **từng người xem**, có sẵn API `POST /datasets/{dataset_id}:query` và dùng được trong trang báo cáo. Plugin khác cần đọc số liệu bằng SQL thì dùng [exported view](../../vi/guides/reporting.md).

## 1. Chốt trước

Chỉ số, chiều, bộ lọc, quyền đọc, có theo scope không, số dòng tối đa.

## 2. Provider

`backend/dataset.go`:

```go
// ticketsDataset is the reporting dataset "tickets.tickets": counts by status and approval state.
type ticketsDataset struct{ m *Module }

func (ticketsDataset) Dataset() module.DatasetSpec {
	l := func(vi, en string) module.I18n { return module.I18n{"vi": vi, "en": en} }
	states := []string{"draft", "pending", "approved", "rejected"}
	return module.DatasetSpec{
		ID: "tickets.tickets", Title: l("Phiếu theo trạng thái", "Tickets by state"),
		Metrics: []module.DatasetMetric{{Name: "count", Label: l("Số lượng", "Count"), Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions: []module.DatasetDimension{
			{Name: "status", Label: l("Trạng thái", "Status"), Type: module.DatasetString, Values: []string{"active", "archived"}},
			{Name: "approval_state", Label: l("Phê duyệt", "Approval"), Type: module.DatasetString, Values: states},
		},
		Filters: []module.DatasetFilter{
			{Name: "status", Label: l("Trạng thái", "Status"), Type: module.DatasetString, Values: []string{"active", "archived"}},
			{Name: "approval_state", Label: l("Phê duyệt", "Approval"), Type: module.DatasetString, Values: states},
		},
		Permissions: []string{"tickets:read"}, MaxRows: 100,
	}
}

// Query: Scoped is false, so the registry has already required tickets:read system-wide.
func (d ticketsDataset) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	return dataset.Run(ctx, d.m.deps.DB, d.Dataset(), q, dataset.Source{
		From:    "tickets.tickets t",
		Columns: map[string]string{"status": "t.status", "approval_state": "t.approval_state"},
		Metrics: map[string]string{"count": "count(*)"},
	})
}

// Extensions registers the dataset; its id must be listed in capabilities.datasets.
func (m *Module) Extensions() module.Extensions {
	return module.Extensions{Datasets: []module.DatasetProvider{ticketsDataset{m}}}
}
```

`Scoped: false` nghĩa là registry chỉ đòi quyền `tickets:read` ở mức hệ thống. Nếu người xem chỉ được thấy một phần dữ liệu, đặt `Scoped: true`, gọi `m.deps.Authz.ScopeFilter(ctx, "tickets:read", "<kind>")` và thêm điều kiện vào `dataset.Source` (`Where`, `Args`) **trước** khi tổng hợp. Cột và biểu thức là hằng trong mã; giá trị người dùng được bind tham số.

## 3. Manifest

```yaml
capabilities:
  datasets: [tickets.tickets]
  slots: [home.widgets]
```

Provider không khai trong `capabilities.datasets` làm plugin bị đánh dấu failed. Thêm capability cần duyệt lại ([vòng đời](../backend/plugin-lifecycle.md)).

```bash
node tools/webkit-plugin/bin/webkit-plugin.mjs sync
git diff plugins.capabilities.json
```

## 4. Widget

Đăng ký slot trong `frontend/index.ts` và viết component theo [Widget](../frontend/widgets.md):

```ts
slots: { 'home.widgets': [{ id: 'tickets-approval', permission: 'tickets:read', component: () => import('./slots/ApprovalSummary') }] },
```

Thêm `report.title` và `approval.states.*` vào `i18n/vi.json`, `en.json`.

## 5. Test

`testkit.NewWithDB` không cài component báo cáo, nên test dựng app với `testkit.ReportingCore()`. `newWorkflowEnv` và `create` là helper trong [ví dụ gán người dùng](user-assignment.md):

```go
// The dataset needs the reporting core component, which testkit.NewWithDB does not install.
func TestDataset(t *testing.T) {
	seed := newWorkflowEnv(t, testkit.NewDirectory())
	create(t, seed)

	query := func(az testkit.Authz) (int, string) {
		app := webkit.New(&config.Config{}).UseCore(testkit.AuditCore(), testkit.ReportingCore()).Use(backend.New()).
			Middleware(contract.Middleware(t), func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					next.ServeHTTP(w, r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()})))
				})
			}).
			SetDeps(func(d *module.Deps) { d.DB, d.Tx, d.Authz = seed.Pool, db.Tx{Pool: seed.Pool}, az })
		if err := app.Build(context.Background()); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/api/v1/datasets/tickets.tickets:query",
			strings.NewReader(`{"group_by":["approval_state"]}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, body := query(testkit.Allow("tickets:read")); code != http.StatusOK || !strings.Contains(body, `["draft",1]`) {
		t.Fatalf("reader: %d %s", code, body)
	}
	if code, body := query(testkit.Allow()); code == http.StatusOK {
		t.Fatalf("no permission must not read the dataset: %s", body)
	} else {
		t.Logf("denied: %d %s", code, body)
	}
}
```

## 6. Chạy

```bash
go test -count=1 ./plugins/tickets/backend/...     # WEBKIT_TEST_DB riêng cho test
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight tickets
```

Kiểm thêm: người không có quyền (403 `permission_denied`), nhóm rỗng, và với dataset scoped thì người chỉ thấy một khách hàng. Test mẫu: [reporting_dataset_test](../../../plugins/inventory/backend/reporting_dataset_test.go).
