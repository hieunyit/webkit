# Duyệt capability lần cài đầu, trạng thái plugin và workspace

Mỗi plugin có một dòng trong `core.plugins` (`state`: `active`, `pending_approval`, `failed`, `tripped`, `missing`; `enabled` là ý định của quản trị viên; `tripped` do cầu dao có hạn `tripped_until` và tự về `active` khi hết hạn, `:disable` thì không bao giờ tự bật lại: docs/DECISIONS.md "2026-12-23: cầu dao plugin tự phục hồi"). Lõi đối chiếu bản build với dòng này khi khởi động ([`reconcile`](../../../go/internal/plugins/plugins.go)) và mọi pod nhận thay đổi qua `LISTEN webkit_plugins`.

## Duyệt khi cài và khi nâng cấp

- **Cài lần đầu, plugin `isolated`**: chỉ duyệt tự động khi `plugins.capabilities.json` có mục khớp (snapshot Git). Không khớp thì `pending_approval`, tập được duyệt rỗng, chờ super admin duyệt trong UI (quyết định A2.1, 2026-12-18).
- **Cài lần đầu, plugin `trusted`**: chỉ snapshot Git khớp (`plugins.capabilities.json`, CODEOWNERS) mới duyệt. Không có thì `pending_approval`, tập được duyệt rỗng, plugin chạy tách biệt cho tới khi deploy mang snapshot khớp. Admin không duyệt trusted qua UI (`409 capability_not_approved`).
- **Nâng cấp** đổi hash capability: `pending_approval`, quyền hiệu lực là giao của bản duyệt cũ và manifest mới, cho tới khi duyệt (UI với isolated, hoặc snapshot Git khớp).
- Dòng `core.plugins` thiếu nghĩa là bản duyệt rỗng; DB không cấp gì cho role plugin đó.
- Công tắc dev `plugins.approval.dev_auto_approve` (hoặc `WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE`), mặc định tắt: bản deploy duyệt lần cài đầu của plugin `isolated`; không áp dụng cho `trusted`; Build bị từ chối nếu bật cùng `deploy_env: production`. Nguồn: [go/webkit/plugins.go](../../../go/webkit/plugins.go), `Manager.firstInstallUnapproved` trong [caps.go](../../../go/internal/plugins/caps.go).

Chi tiết: [hướng dẫn plugin](../../guides/plugins.md) mục Approval mode, [quyết định A2](../../DECISIONS.md) và `TestA2_*`, `TestR04_*` trong [go/webkit](../../../go/webkit/a2_bootstrap_test.go).

## Nhiều replica

`Prepare`/`Sync` lấy cùng khóa dòng `core.locks plugins.sync`, nên pod khởi động cùng lúc chỉ ghi một lần. Pod có bản build **thiếu** plugin đánh dấu dòng của plugin đó là `missing` cho cả cụm (không xóa dòng, bản duyệt hay dữ liệu); khi pod có plugin khởi động lại, dòng về `active`. Khi rollback hoặc rolling update, plugin tạm bị chặn trên các pod còn lại.

## Workspace

`d.Workspace` là thư mục riêng của plugin (mode 0700, quota, TTL, dọn định kỳ). Bố cục trên đĩa: `<plugins.workspace.dir>/webkit-workspaces/<deployment>/<plugin>`; thư mục deployment có file `.webkit-workspace`, và app từ chối khởi động nếu `dir` chứa dữ liệu không do webkit tạo. Khóa cấu hình: `plugins.workspace.dir`, `deployment` (mặc định suy từ `app.name`), `quota_mb` (256), `max_file_mb`, `ttl` (1h), `cleanup_interval` (10m). Thư mục plugin bị xóa khi plugin không `active` hoặc không còn trong bản build. Hai pod dùng chung một volume cùng deployment thì chung thư mục plugin và chung các lần xóa: dùng một volume cho mỗi pod ([runbook 2.0b](../../runbook.md)). Nguồn: [workspace.go](../../../go/internal/platform/workspace/workspace.go), [wirePluginWorkspace](../../../go/webkit/plugins.go).
