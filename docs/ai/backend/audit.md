# Audit cùng transaction

Mọi thay đổi dữ liệu do người dùng hoặc service account gây ra cần một dòng audit, ghi trong **cùng transaction** với dữ liệu. Core nối chuỗi và ký các dòng này; plugin không sửa được audit.

## API

```go
type Change struct {
	Audit module.AuditEntry
	Event string // loại event phát kèm, "" = không
	Data  any
}
func module.Write[T any](ctx context.Context, d module.Deps,
	fn func(tx pgx.Tx) (T, *module.Change, error)) (T, error)
func (d module.Deps) Record(ctx context.Context, tx pgx.Tx, c *module.Change) error

type AuditEntry struct {
	Action     string    // đã khai ở AuditActions
	TargetType string
	TargetID   uuid.UUID
	Changes    map[string]any
	Reason     string
	Scope      *ScopeRef
	BatchID    uuid.UUID
	Result     string   // "success" (mặc định) | "failure" | "denied"
	Fields     []string // thu hẹp allowlist của dòng này
}
```

`Write` mở tx, chạy `fn`, ghi event rồi audit, commit. Lỗi bất kỳ thì rollback hết. `Change == nil` thì commit không audit (ví dụ không có gì đổi). Đã có tx sẵn (import, transfer) thì gọi `d.Record(ctx, tx, c)`.

## Khai action

```go
var fields = []string{"name", "kind", "status", "owner_user_id"}

func (*InventoryModule) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action("resource.update", "Cập nhật tài nguyên", "Update resource").WithFields(fields...),
	}
}
```

Plugin khai cả `capabilities.audit_actions: ["resource.*"]`. Tên bắt đầu bằng id plugin hoặc resource đã khai.

## Ghi

```go
res, err := module.Write(ctx, m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
	res, diff, err := m.rows().Update(r, tx, id, edit)
	if err != nil || diff == nil {
		return res, nil, err
	}
	return res, &module.Change{
		Audit: module.AuditEntry{Action: "resource.update", TargetType: "resource", TargetID: res.ID,
			Changes: diff, Scope: scopeRefOf(res.ScopeID)},
		Event: "inventory.resource.updated",
		Data:  map[string]any{"id": res.ID},
	}, nil
})
```

`diff` từ `crud.Diff` có dạng `{"before":{...},"after":{...}}`.

## Trường được ghi

- Có allowlist (`AuditEntry.Fields` ưu tiên hơn `AuditAction.WithFields`): chỉ khoá trong danh sách được giữ, kể cả trong `before`/`after`.
- Không có allowlist: giữ giá trị đơn, list giá trị đơn và cặp before/after; object lồng bị bỏ.
- Khoá chứa `password`, `secret`, `token`, `api_key`, `private_key`, `credential`, `authorization`, `cookie`, `session_id`, `totp`, `recovery_code`, `mfa_code`, `csrf`, `passphrase`, `passwd`, `client_key` bị che ở mọi cấp.
- Đừng đưa PII không cần thiết vào audit.

## Đọc lịch sử

`GET /api/v1/audit-events?target_type=resource&target_id=<id>` (quyền `audit:read`). Plugin không cần bảng lịch sử riêng.

## Lỗi

| Tình huống | Kết quả |
|---|---|
| Action chưa khai trong capability của plugin | `InTx` trả lỗi, tx rollback |
| Ghi thiếu `Change` | không có dòng audit, không có lỗi: test phải bắt |
| Người dùng bị từ chối quyền ghi | core tự ghi `authz.permission_denied` |

`module.ErrNoAudit`: `Deps` không có audit (test cấu hình thiếu). Trong test dùng `testkit.AuditCore()`.

## Test

Mỗi thao tác ghi tạo đúng một dòng; thao tác không đổi gì hoặc lỗi (412, 409) không tạo dòng.

```go
e := testkit.NewWithDB(t, testkit.Allow("resource:write"), testkit.AuditCore(), inventory.Module())
// sau khi gọi API:
var n int
e.Pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE action = $1 AND target_id = $2`, "resource.create", id).Scan(&n)
```

## Sai lầm hay gặp

- Ghi audit sau commit: mất dòng khi lỗi giữa chừng.
- Publish event hoặc enqueue ngoài tx.
- Đưa nguyên struct vào `Changes` thay vì diff đã lọc.

## Nguồn

[`write.go`](../../../go/module/write.go), [`write_tx_test.go`](../../../go/module/write_tx_test.go), [`store.go`](../../../plugins/inventory/backend/store.go), [hướng dẫn module](../../vi/guides/module-authoring.md#ghi--audit--event-trong-một-tx-modulewrite).
