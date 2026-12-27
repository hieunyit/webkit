# Phê duyệt: gửi, duyệt, từ chối

Thêm luồng phê duyệt vào plugin `tickets` sau [CRUD](simple-crud.md) và [gán người dùng](user-assignment.md). Mã dưới đã chạy trên plugin sinh bằng generator. Đây là phê duyệt **nghiệp vụ**, khác với [duyệt capability plugin](../../vi/guides/plugins.md).

## 0. Chốt trước

```text
draft ──submit──▶ pending ──approve──▶ approved
                     │
                     └──reject (cần lý do)──▶ rejected ──submit──▶ pending
```

| Câu hỏi | Ví dụ này chọn |
|---|---|
| Ai gửi | `tickets:write` |
| Ai duyệt | `tickets:approve` (role Owner) |
| Tự duyệt bản mình gửi | Không: 409 `self_action_forbidden` |
| Sửa/xoá khi đang chờ hoặc đã duyệt | Không: 409 `invalid_state_transition` |
| Hai người quyết định cùng lúc | Khoá hàng và `If-Match`: chỉ một lần thắng |

## 1. Dữ liệu

Cột `approval_state`, `submitted_by`, `decided_by`, `decision_note` nằm trong migration của [bước gán người](user-assignment.md#2-migration). Thêm chúng vào `Item`, `selectItem`, `returning`.

## 2. Quyền và audit

```go
module.Perm("tickets:approve", "Duyệt Tickets", "Approve Tickets", module.RoleOwner),

module.Action("tickets.submit", "Gửi duyệt Tickets", "Submit Tickets").WithFields("approval_state"),
module.Action("tickets.approve", "Duyệt Tickets", "Approve Tickets").WithFields("approval_state"),
module.Action("tickets.reject", "Từ chối Tickets", "Reject Tickets").WithFields("approval_state"),
```

`permissions: ["tickets:*"]` và `audit_actions: ["tickets.*"]` trong manifest đã bao các tên này.

## 3. Route và chuyển trạng thái

```go
r.POST("/tickets/{item_id}:submit", m.decide(submitT), module.Require("tickets:write"), module.RequireIfMatch(),
	module.Summary("Submit a ticket for approval"))
r.POST("/tickets/{item_id}:approve", m.decide(approveT), module.Require("tickets:approve"), module.RequireIfMatch(),
	module.Summary("Approve a ticket"))
r.POST("/tickets/{item_id}:reject", m.decide(rejectT), module.Require("tickets:approve"), module.RequireIfMatch(),
	module.Summary("Reject a ticket"))
```

`backend/approval.go`:

```go
type decisionBody struct {
	Note string `json:"note" validate:"trim,runes=..500"`
}

type transition struct {
	from  []string
	to    string
	audit string
}

var (
	submitT  = transition{from: []string{"draft", "rejected"}, to: "pending", audit: "tickets.submit"}
	approveT = transition{from: []string{"pending"}, to: "approved", audit: "tickets.approve"}
	rejectT  = transition{from: []string{"pending"}, to: "rejected", audit: "tickets.reject"}
)

// editable: a record that is waiting for a decision, or approved, can no longer be changed or deleted.
func editable(it Item) error {
	if it.ApprovalState == "pending" || it.ApprovalState == "approved" {
		return apierr.New("invalid_state_transition")
	}
	return nil
}

// decide runs one state transition under a row lock, so two concurrent decisions cannot both win.
func (m *Module) decide(t transition) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := itemID(r)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		var body decisionBody
		if err := httpx.Decode(r, &body); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		body.Note = strings.TrimSpace(body.Note)
		if errs := validate.Fields(&body); len(errs) > 0 {
			httpx.Fail(w, r, apierr.Validation(errs...))
			return
		}
		if t.to == "rejected" && body.Note == "" {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/note", "required", "A reason is required to reject")))
			return
		}
		actor, ok := module.ActorFrom(r.Context())
		if !ok {
			httpx.Fail(w, r, apierr.New("unauthenticated"))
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
			if !contains(t.from, old.ApprovalState) {
				return Item{}, nil, apierr.New("invalid_state_transition")
			}
			if t.to != "pending" && old.SubmittedBy != nil && *old.SubmittedBy == actor.ID {
				return Item{}, nil, apierr.New("self_action_forbidden") // no self-approval
			}
			submittedBy, decidedBy := old.SubmittedBy, old.DecidedBy
			if t.to == "pending" {
				submittedBy, decidedBy = &actor.ID, nil
			} else {
				decidedBy = &actor.ID
			}
			next, err := one(r.Context(), tx, `UPDATE tickets.tickets SET approval_state = $2, submitted_by = $3, decided_by = $4,
				decision_note = $5, version = version + 1, updated_at = now() WHERE id = $1 `+returning,
				id, t.to, submittedBy, decidedBy, body.Note)
			return next, &module.Change{Audit: module.AuditEntry{Action: t.audit, TargetType: "tickets", TargetID: id,
				Changes: map[string]any{"before": map[string]any{"approval_state": old.ApprovalState}, "after": map[string]any{"approval_state": t.to}}}}, err
		})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		etag.Set(w, it.Version)
		httpx.JSON(w, http.StatusOK, it)
	}
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
```

Thứ tự trong transaction: khoá hàng → `If-Match` → trạng thái hợp lệ → luật tự duyệt → ghi và audit. `module.Write` rollback cả hai nếu audit lỗi.

Khoá sửa và xoá: trong `handlePatch` và `handleDelete`, ngay sau `etag.CheckIfMatch`:

```go
if err := editable(old); err != nil {
	return Item{}, nil, err // handleDelete: struct{}{}
}
```

## 4. Hợp đồng

Ba path `POST`, `x-permission` đúng như route, header `If-Match` và `Idempotency-Key`, body `TicketsDecision { note?: string ≤ 500 }`, response 200 `TicketsItem` kèm `ETag`, lỗi 400, 401, 403, 404, 409, 412, 422, 428. Thêm 409 cho `PATCH` và `DELETE`. Thêm bốn trường mới vào `TicketsItem` (`readOnly`). Chạy `webkit-plugin sync`.

## 5. Frontend

`pages/ApprovalActions.tsx`: chỉ hiện nút hợp lệ với trạng thái và quyền; server vẫn kiểm lại.

```tsx
import { useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { createTypedClient, useAuth, usePermission } from '@hieunyit/webkit-core';
import { Button, FormDialog, FormField, Input, versionIfMatch } from '@hieunyit/webkit-ui';
import type { paths } from '../api/schema';
import type { Item } from '../fields';

export function ApprovalActions({ item }: { item: Item }) {
  const { t } = useTranslation('tickets');
  const { api } = useAuth();
  const client = useMemo(() => createTypedClient<paths>(api), [api]);
  const qc = useQueryClient();
  const canWrite = usePermission('tickets:write').allowed;
  const canApprove = usePermission('tickets:approve').allowed;
  const [rejecting, setRejecting] = useState(false);
  const [note, setNote] = useState('');

  // errors without onError are shown by the shell as a toast translated from `code` (412 gets the conflict text)
  const act = useMutation({
    mutationFn: ({ action, note }: { action: 'submit' | 'approve' | 'reject'; note?: string }) =>
      client.POST(`/tickets/{item_id}:${action}`, {
        path: { item_id: item.id },
        body: note ? { note } : {},
        ifMatch: versionIfMatch(item.version),
      }),
    onSuccess: () => {
      setRejecting(false);
      setNote('');
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ['tickets'] }),
  });

  return (
    <div className="flex gap-2">
      {canWrite && (item.approval_state === 'draft' || item.approval_state === 'rejected') && (
        <Button size="sm" disabled={act.isPending} onClick={() => act.mutate({ action: 'submit' })}>
          {t('approval.submit')}
        </Button>
      )}
      {canApprove && item.approval_state === 'pending' && (
        <>
          <Button size="sm" disabled={act.isPending} onClick={() => act.mutate({ action: 'approve' })}>
            {t('approval.approve')}
          </Button>
          <Button size="sm" variant="danger" disabled={act.isPending} onClick={() => setRejecting(true)}>
            {t('approval.reject')}
          </Button>
        </>
      )}
      <FormDialog
        open={rejecting}
        onClose={() => setRejecting(false)}
        title={t('approval.rejectTitle')}
        submitLabel={t('approval.reject')}
        submitDisabled={!note.trim()}
        isSubmitting={act.isPending}
        isDirty={note !== ''}
        onSubmit={(e) => {
          e.preventDefault();
          act.mutate({ action: 'reject', note: note.trim() });
        }}
      >
        <FormField label={t('approval.reason')} required>
          <Input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} />
        </FormField>
      </FormDialog>
    </div>
  );
}
```

Khoá i18n `approval.*` (gồm `approval.states.<state>`) ở cả `vi` và `en`.

## 6. Test

Dùng helper `newWorkflowEnv` và `create` của [ví dụ gán người dùng](user-assignment.md#6-test).

```go
func TestApproval(t *testing.T) {
	e := newWorkflowEnv(t, testkit.NewDirectory())
	path, tag := create(t, e)
	submitter, approver := testkit.NewUser(t, e.Pool), testkit.NewUser(t, e.Pool)

	act := func(who uuid.UUID, action, tag string, body map[string]any) testkit.Resp {
		return e.Do("POST", path+":"+action, body, testkit.As(who), testkit.Header("If-Match", tag))
	}
	sub := act(submitter, "submit", tag, map[string]any{})
	if sub.Code != http.StatusOK || sub.JSON()["approval_state"] != "pending" {
		t.Fatalf("submit: %d %s", sub.Code, sub.Body)
	}
	tag = sub.Header().Get("ETag")
	patch := testkit.ContentType("application/merge-patch+json")
	if r := e.Do("PATCH", path, map[string]any{"name": "X"}, patch, testkit.Header("If-Match", tag)); r.ProblemCode() != "invalid_state_transition" {
		t.Fatalf("edit while pending: %d %s", r.Code, r.Body)
	}
	if r := act(submitter, "approve", tag, map[string]any{}); r.Code != http.StatusConflict || r.ProblemCode() != "self_action_forbidden" {
		t.Fatalf("self approval: %d %s", r.Code, r.Body)
	}
	if r := act(approver, "reject", tag, map[string]any{}); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reject without note: %d %s", r.Code, r.Body)
	}
	ok := act(approver, "approve", tag, map[string]any{})
	if ok.Code != http.StatusOK || ok.JSON()["approval_state"] != "approved" {
		t.Fatalf("approve: %d %s", ok.Code, ok.Body)
	}
	if r := act(approver, "approve", tag, map[string]any{}); r.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale version: %d %s", r.Code, r.Body)
	}
	if r := act(approver, "approve", ok.Header().Get("ETag"), map[string]any{}); r.ProblemCode() != "invalid_state_transition" {
		t.Fatalf("approve twice: %d %s", r.Code, r.Body)
	}
}
```

## 7. Chạy và kiểm

```bash
node tools/webkit-plugin/bin/webkit-plugin.mjs sync
go test -count=1 ./plugins/tickets/backend/...
npm --prefix web test -- plugins/tickets
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight tickets
```

Mở rộng tiếp: phê duyệt nhiều cấp, người duyệt theo scope (dùng [`module.Scoped`](../backend/permissions.md)), [thông báo](../backend/notifications.md) cho người duyệt.
