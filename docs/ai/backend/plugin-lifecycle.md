# Duyệt capability lần cài đầu, trạng thái plugin và workspace

Đọc trang này khi plugin không chạy, mới cài, mới nâng cấp, hoặc thêm capability. Capability đã khai trong `plugin.yaml` chỉ có hiệu lực sau khi được duyệt.

## Trạng thái

`core.plugins.state`: `active`, `pending_approval`, `failed`, `tripped`, `missing`. `enabled` là ý muốn của quản trị, tách khỏi state.

- `failed`: khởi tạo lỗi (role, mật khẩu, migration, spec dataset). Sửa nguyên nhân rồi khởi động lại.
- `tripped`: cầu dao mở do lỗi liên tục; tự phục hồi sau `tripped_until` ([quyết định](../../DECISIONS.md)). `:disable` không tự phục hồi.
- `missing`: bản build không còn plugin. Dòng, approval và dữ liệu được giữ.

Plugin không `active` trả 404 `plugin_disabled` hoặc 503 `plugin_unavailable`; job và delivery của nó chờ, trừ việc `Obligation`.

## Cài lần đầu

Plugin cách ly (`isolation: isolated`, mặc định):

1. Tự duyệt nếu `approval_mode: git` và `plugins.capabilities.json` có mục khớp (tệp được CODEOWNERS xem xét), hoặc bật công tắc dev.
2. Nếu không, `pending_approval` với tập quyền rỗng. Super admin duyệt trong phiên đã nâng quyền.

Plugin `trusted` chỉ nhận snapshot git khớp; duyệt trên UI trả 409 `capability_not_approved`.

Công tắc dev `plugins.approval.dev_auto_approve` (`WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE`) mặc định tắt, chỉ cho plugin cách ly; `Build` từ chối khi `deploy_env` là production.

Thiếu dòng approval nghĩa là quyền rỗng.

## Nâng cấp

Đổi tập capability làm đổi approval hash: `pending_approval`. Quyền hiệu lực là giao của approval cũ và manifest mới, nên quyền mới chưa dùng được và quyền đã bỏ mất hiệu lực. Duyệt với hash không còn khớp trả 409 `capability_hash_mismatch`.

Sau khi sửa manifest: chạy `node tools/webkit-plugin/bin/webkit-plugin.mjs sync` và `check`, rồi cập nhật approval theo [hướng dẫn](../../en/guides/plugins.md#isolation-levels-tiers-and-approval).

## Phụ thuộc giữa plugin

```yaml
requires: [inventory]
capabilities:
  plugin_read: [inventory.resources_summary]   # phía đọc
  exports: [resources_summary]                 # phía cho đọc
```

View của plugin đích nằm trong schema `<id>_api`. `SELECT` chỉ được cấp khi cả hai plugin active, enabled và đã duyệt. Tắt plugin đang được phụ thuộc trả 409 `plugin_required_by`; bật khi phụ thuộc đang tắt: 409 `dependency_disabled`.

## Nhiều replica

`Prepare`/`Sync` khoá `core.locks` `plugins.sync`. Một bản build thiếu plugin đánh dấu `missing` cho cả cụm, nên rollback giữa hai bản khác tập plugin cần chú ý.

## Workspace

Mỗi plugin có một thư mục tạm trên máy chủ: xem [Workspace](workspace.md). Đặt `plugins.workspace.dir` là thư mục rỗng hoặc đã có `webkit-workspaces`; ứng dụng từ chối khởi động nếu thư mục có dữ liệu khác. Nên một volume cho mỗi pod ([runbook](../../vi/runbook.md)).

## Gỡ lỗi

1. `GET /plugins` xem state và lý do.
2. Log lúc khởi động: `deps_failed`, capability thiếu.
3. Lỗi `permission_denied` hoặc `PermissionError "capabilities.x"` trong plugin: capability chưa khai hoặc chưa duyệt.
4. `node tools/webkit-plugin/bin/webkit-plugin.mjs check` trước khi push.

## Test

`moduletest`: `Capabilities.Revoke(..)` để chạy đường bị từ chối. Luồng duyệt đầy đủ cần DB: [`plugin_bootstrap_test.go`](../../../go/webkit/plugin_bootstrap_test.go).

## Nguồn

[`plugins.go`](../../../go/internal/plugins/plugins.go), [`caps.go`](../../../go/internal/plugins/caps.go), [`api.go`](../../../go/internal/plugins/api.go), [hướng dẫn plugin](../../en/guides/plugins.md), [cách ly](../../en/guides/plugin-isolation.md).
