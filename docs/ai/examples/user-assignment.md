# Gán người dùng cho bản ghi

Thêm người phụ trách vào plugin `tickets` của [CRUD](simple-crud.md): lưu UUID, kiểm ở server, tìm người trên UI, hiện tên trong danh sách. Mã dưới đã chạy trên plugin sinh bằng generator. Mẫu tương tự dùng `Deps.Users`: `owner_user_id` của [Inventory](../../../plugins/inventory/backend/store.go).

## 0. Chốt trước

Ai được gán (`tickets:write`), ai nhận được (người đang hoạt động; cùng khách hàng hay không), có cho bỏ gán không. Ở đây: người đang hoạt động, cho bỏ gán bằng `null`.

## 1. Capability

```bash
wk="node tools/webkit-plugin/bin/webkit-plugin.mjs"
$wk add capability iam.directory --plugin tickets --profile internal@1
```

`iam.directory` là bundle cho `users_public` và `users_directory` (id, tên, trạng thái; không có email). Bundle cần `profile`; lệnh thêm cả hai vào `plugin.yaml` và in diff cần duyệt. Xem [Directory](../backend/directory.md).

## 2. Migration

File mới, không sửa file cũ. Ví dụ này thêm luôn cột cho [phê duyệt](approval.md):

```sql
-- backend/migrations/<timestamp>_assign_approve.sql
-- +goose Up
ALTER TABLE tickets.tickets
    ADD COLUMN assignee_id uuid,
    ADD COLUMN approval_state text NOT NULL DEFAULT 'draft'
        CHECK (approval_state IN ('draft', 'pending', 'approved', 'rejected')),
    ADD COLUMN submitted_by uuid,
    ADD COLUMN decided_by uuid,
    ADD COLUMN decision_note text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE tickets.tickets
    DROP COLUMN assignee_id, DROP COLUMN approval_state, DROP COLUMN submitted_by,
    DROP COLUMN decided_by, DROP COLUMN decision_note;
```

Rồi mở rộng `Item`, `selectItem`, `returning` trong `handlers.go` ([vì sao](simple-crud.md#5-đổi-schema)):

```go
AssigneeID   *uuid.UUID `json:"assignee_id" db:"assignee_id"`
AssigneeName string     `json:"assignee_name,omitempty" db:"-"` // không phải cột
```

## 3. Backend

`backend/assign.go`:

```go
// checkAssignee: the id must name an active user. The plugin has no foreign key to core.users.
func (m *Module) checkAssignee(ctx context.Context, id *uuid.UUID) error {
	if id == nil {
		return nil // unassign
	}
	if !m.deps.Directory.Available() {
		return apierr.New("unavailable")
	}
	u, err := m.deps.Directory.Users.Get(ctx, *id)
	if errors.Is(err, module.ErrNotFound) || (err == nil && u.Status != "active") {
		return apierr.Validation(apierr.Field("/assignee_id", "not_found_reference", "Assignee not found or not active"))
	}
	return err
}

type assignBody struct {
	AssigneeID *uuid.UUID `json:"assignee_id"` // null removes the assignee
}

// handleAssign: POST /tickets/{item_id}:assign (If-Match required).
func (m *Module) handleAssign(w http.ResponseWriter, r *http.Request) {
	id, err := itemID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var body assignBody
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.checkAssignee(r.Context(), body.AssigneeID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	it, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
		old, err := one(r.Context(), tx, selectItem+" WHERE t.id = $1 FOR UPDATE", id)
		if err != nil {
			return Item{}, nil, err
		}
		if err := etag.CheckIfMatch(r, old.Version); err != nil {
			return Item{}, nil, err
		}
		if sameID(old.AssigneeID, body.AssigneeID) {
			return old, nil, nil // no change: no new version, no audit entry
		}
		next, err := one(r.Context(), tx, `UPDATE tickets.tickets SET assignee_id = $2, version = version + 1, updated_at = now()
			WHERE id = $1 `+returning, id, body.AssigneeID)
		return next, &module.Change{Audit: module.AuditEntry{Action: "tickets.assign", TargetType: "tickets", TargetID: id,
			Changes: map[string]any{"before": map[string]any{"assignee_id": old.AssigneeID}, "after": map[string]any{"assignee_id": body.AssigneeID}}}}, err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, it.Version)
	httpx.JSON(w, http.StatusOK, it)
}

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

type assignee struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// handleAssignees: GET /tickets/assignees?q= feeds the picker (first 20 active matches).
func (m *Module) handleAssignees(w http.ResponseWriter, r *http.Request) {
	if !m.deps.Directory.Available() {
		httpx.Fail(w, r, apierr.New("unavailable"))
		return
	}
	page, err := m.deps.Directory.Users.Search(r.Context(), r.URL.Query().Get("q"), module.PageRequest{Limit: 20})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out := []assignee{}
	for _, u := range page.Items {
		if u.Status == "active" {
			out = append(out, assignee{ID: u.ID, Name: u.Name})
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

// expandAssignees adds assignee_name to a page of items with one batched directory read.
func (m *Module) expandAssignees(ctx context.Context, items []Item) error {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		if it.AssigneeID != nil {
			ids = append(ids, *it.AssigneeID)
		}
	}
	if len(ids) == 0 || !m.deps.Directory.Available() {
		return nil // nothing to look up, or no directory (testkit, core component)
	}
	names, err := module.UserNames(ctx, m.deps.Directory.Users, ids)
	if err != nil {
		return err
	}
	for i := range items {
		if id := items[i].AssigneeID; id != nil {
			items[i].AssigneeName = names[*id] // "" for a deleted user
		}
	}
	return nil
}
```

Route trong `plugin.go`, cùng audit action:

```go
module.Action("tickets.assign", "Giao Tickets", "Assign Tickets").WithFields("assignee_id"),

r.GET("/tickets/assignees", m.handleAssignees, module.Require("tickets:write"), module.Summary("Search assignees"))
r.POST("/tickets/{item_id}:assign", m.handleAssign, module.Require("tickets:write"), module.RequireIfMatch(),
	module.Summary("Assign a ticket"))
```

Trong `Fetch` của danh sách, gọi `m.expandAssignees(ctx, items)` trước khi trả về: một lần đọc cho cả trang, không phải mỗi dòng.

`Deps.Directory` rỗng khi plugin không có capability (và trong `testkit.NewWithDB`), nên kiểm `Available()` trước khi gọi; `webkit-plugin doctor` cảnh báo `WEBKIT-SDK-002` nếu quên.

## 4. Hợp đồng

Thêm hai path vào `api/tickets.openapi.yaml`, thêm `assignee_id` (`type: [string, 'null']`) và `assignee_name` vào `TicketsItem`, và schema body:

```yaml
TicketsAssign:
  type: object
  required: [assignee_id]
  additionalProperties: false
  properties:
    assignee_id:
      type: [string, 'null']
      format: uuid
```

Mỗi path ghi `x-permission` trùng quyền ở route và khai đủ mã lỗi (401, 403, 404, 409, 412, 422, 428); test hợp đồng báo lỗi nếu handler trả thứ spec không khai. Chạy `$wk sync`.

## 5. Frontend

`pages/AssignDialog.tsx`:

```tsx
import { useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import { FormDialog, FormErrorSummary, FormField, Input, Select, applyProblemErrorsToForm, useWebkitForm, versionIfMatch } from '@hieunyit/webkit-ui';
import { z } from 'zod';
import type { paths } from '../api/schema';
import type { Item } from '../fields';

const schema = z.object({ assignee_id: z.string() }); // '' = unassigned

export function AssignDialog({ item, onClose }: { item: Item | null; onClose: () => void }) {
  const { t } = useTranslation('tickets');
  const { api } = useAuth();
  const client = useMemo(() => createTypedClient<paths>(api), [api]);
  const qc = useQueryClient();
  const [q, setQ] = useState('');
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(schema, { defaultValues: { assignee_id: '' } });
  useEffect(() => {
    if (item) form.reset({ assignee_id: item.assignee_id ?? '' });
    setQ('');
    setErrors([]);
  }, [item, form]);

  const users = useQuery({
    queryKey: ['tickets', 'assignees', q],
    queryFn: () => client.GET('/tickets/assignees', { query: { q } }),
    enabled: Boolean(item),
  });

  const onSubmit = form.handleSubmit(async (values) => {
    if (!item) return;
    setErrors([]);
    try {
      await client.POST('/tickets/{item_id}:assign', {
        path: { item_id: item.id },
        body: { assignee_id: values.assignee_id || null },
        ifMatch: versionIfMatch(item.version),
      });
      onClose();
      await qc.invalidateQueries({ queryKey: ['tickets'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['assignee_id']));
    }
  });

  return (
    <FormDialog open={Boolean(item)} onClose={onClose} title={t('assign.title')} isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty} onSubmit={onSubmit}>
      <FormErrorSummary errors={errors} />
      <FormField label={t('assign.search')}>
        <Input value={q} onChange={(e) => setQ(e.target.value)} />
      </FormField>
      <FormField label={t('assign.assignee')} error={form.formState.errors.assignee_id?.message}>
        <Select {...form.register('assignee_id')}>
          <option value="">{t('assign.none')}</option>
          {users.data?.items.map((u) => (
            <option key={u.id} value={u.id}>{u.name}</option>
          ))}
        </Select>
      </FormField>
    </FormDialog>
  );
}
```

Mở dialog từ một cột của danh sách; khoá nút khi thiếu `tickets:write`. Thêm khoá `assign.*` vào cả `vi.json` và `en.json`.

## 6. Test

Testkit không dựng Directory cho plugin, nên bọc module và tiêm bản giả:

```go
// newWorkflowEnv: testkit does not build the plugin-only Deps.Directory, so the test injects the fake of testkit.
func newWorkflowEnv(t *testing.T, dir *testkit.Directory) *testkit.Env {
	t.Helper()
	m := &withDirectory{Plugin: backend.New(), dir: dir.Directory()}
	return testkit.NewWithDB(t, testkit.Allow("tickets:read", "tickets:write", "tickets:approve"), m)
}

type withDirectory struct {
	module.Plugin
	dir module.Directory
}

func (w *withDirectory) Init(ctx context.Context, d module.Deps) error {
	d.Directory = w.dir
	return w.Plugin.Init(ctx, d)
}

// Extensions is forwarded explicitly: embedding module.Plugin does not expose optional interfaces.
func (w *withDirectory) Extensions() module.Extensions {
	return w.Plugin.(interface{ Extensions() module.Extensions }).Extensions()
}

func create(t *testing.T, e *testkit.Env) (path, tag string) {
	t.Helper()
	r := e.Do("POST", "/api/v1/tickets", map[string]any{"name": "Printer", "attributes": map[string]any{"priority": "low"}})
	if r.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", r.Code, r.Body)
	}
	id, _ := r.JSON()["id"].(string)
	return "/api/v1/tickets/" + id, r.Header().Get("ETag")
}

func TestAssign(t *testing.T) {
	dir := testkit.NewDirectory()
	active := dir.AddUser("An")
	disabled := dir.AddUser("Binh")
	disabled.Status = "disabled"
	dir.PutUser(disabled)
	e := newWorkflowEnv(t, dir)
	path, tag := create(t, e)

	for _, bad := range []uuid.UUID{uuid.New(), disabled.ID} {
		r := e.Do("POST", path+":assign", map[string]any{"assignee_id": bad}, testkit.Header("If-Match", tag))
		if r.Code != http.StatusUnprocessableEntity {
			t.Fatalf("assign %s: %d %s", bad, r.Code, r.Body)
		}
	}
	r := e.Do("POST", path+":assign", map[string]any{"assignee_id": active.ID}, testkit.Header("If-Match", tag))
	if r.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", r.Code, r.Body)
	}
	found := e.Do("GET", "/api/v1/tickets/assignees?q=A", nil)
	if found.Code != http.StatusOK || !strings.Contains(found.Body.String(), active.ID.String()) {
		t.Fatalf("assignees: %d %s", found.Code, found.Body)
	}
	list := e.Do("GET", "/api/v1/tickets", nil)
	var page struct {
		Items []struct {
			AssigneeName string `json:"assignee_name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].AssigneeName != "An" {
		t.Fatalf("list names: %v %s", err, list.Body)
	}
}
```

## 7. Chạy

```bash
$wk sync
go test -count=1 ./plugins/tickets/backend/...
npm --prefix web run typecheck && npm --prefix web run check:i18n
$wk preflight tickets
```

## Lỗi hay gặp

| Hiện tượng | Nguyên nhân |
|---|---|
| Lỗi `needs profile` khi `add capability` | Thiếu `--profile` cho bundle |
| Plugin bị chặn sau deploy | Capability đổi, chưa duyệt lại |
| Panic trong test khi gọi Directory | Thiếu `Available()` |
| Tên rỗng | Người dùng đã xoá: hiển thị "chưa rõ", đừng lỗi |

Nếu dữ liệu gắn với người bị xoá tài khoản, xem transfer và DSAR trong [ext.go của Inventory](../../../plugins/inventory/backend/ext.go).
