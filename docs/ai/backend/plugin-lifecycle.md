# Duyệt capability lần cài đầu, trạng thái plugin và workspace

Mỗi plugin có một dòng trong `core.plugins` (`state`: `active`, `pending_approval`, `failed`, `tripped`, `missing`; `enabled` là ý định của quản trị viên; `tripped` do cầu dao có hạn `tripped_until` và tự về `active` khi hết hạn, `:disable` thì không bao giờ tự bật lại: docs/DECISIONS.md "2026-12-23: cầu dao plugin tự phục hồi"). Lõi đối chiếu bản build với dòng này khi khởi động ([`reconcile`](../../../go/internal/plugins/plugins.go)) và mọi pod nhận thay đổi qua `LISTEN webkit_plugins`.

## Duyệt khi cài và khi nâng cấp

- **Cài lần đầu, plugin `isolated`**: duyệt tự động với `approval_mode: git` và mục khớp trong `plugins.capabilities.json`, hoặc qua công tắc dev bên dưới. Nếu chưa được duyệt thì `pending_approval`, tập được duyệt rỗng, chờ super admin duyệt trong phiên đã xác thực nâng cao.
- **Cài lần đầu, plugin `trusted`**: chỉ snapshot Git khớp (`plugins.capabilities.json`, CODEOWNERS) mới duyệt. Không có thì `pending_approval`, tập được duyệt rỗng. Chỉ bản deploy mang snapshot khớp mới phê duyệt được. API duyệt qua UI trả `409 capability_not_approved`.
- **Nâng cấp** đổi hash duyệt (gồm capability và các trường bảo mật của manifest): plugin chờ duyệt vào `pending_approval`. Tập capability hiệu lực là giao của bản duyệt cũ và manifest mới. Một số đường truy cập yêu cầu trạng thái `active`, như `plugin_read` bên dưới.
- Dòng `core.plugins` thiếu nghĩa là bản duyệt rỗng. Core chặn quyền đọc qua `core_api` và `plugin_read` của role đó.
- Công tắc dev `plugins.approval.dev_auto_approve` (hoặc `WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE`), mặc định tắt: bản deploy duyệt lần cài đầu của plugin `isolated`; không áp dụng cho `trusted`; Build bị từ chối nếu bật cùng `deploy_env: production`. Nguồn: [go/webkit/plugins.go](../../../go/webkit/plugins.go), `Manager.firstInstallUnapproved` trong [caps.go](../../../go/internal/plugins/caps.go).

Chi tiết: [hướng dẫn plugin](../../guides/plugins.md) mục Approval mode, [quyết định duyệt lần cài đầu](../../DECISIONS.md), [API duyệt](../../../go/internal/plugins/api.go) và test khởi động trong [go/webkit](../../../go/webkit/plugin_bootstrap_test.go).

## Đọc dữ liệu giữa các plugin

Plugin đọc khai báo `requires: [target]` và `capabilities.plugin_read: [target.summary]`. Plugin đích khai báo `capabilities.exports: [summary]` và tạo đối tượng trong schema `target_api` bằng migration. Core cấp `SELECT` cho role plugin đọc khi cả hai plugin đều `active`, `enabled` và mục tương ứng đã được duyệt ở cả hai phía. Đọc qua pool của plugin đọc. Khi trạng thái hoặc bản duyệt thay đổi, core đối chiếu lại grant, kể cả khi plugin đọc đã rời bản build. [Kiểm tra manifest](../../../go/webkit/plugins.go), [áp quyền SQL](../../../go/internal/migrations/core/202612231204_plugin_read_active.sql), [test thu hồi grant](../../../go/webkit/plugin_approval_security_test.go).

## Nhiều replica

`Prepare`/`Sync` lấy cùng khóa dòng `core.locks plugins.sync`, nên pod khởi động cùng lúc chỉ ghi một lần. Pod có bản build **thiếu** plugin đánh dấu dòng của plugin đó là `missing` cho cả cụm (không xóa dòng, bản duyệt hay dữ liệu); khi pod có plugin khởi động lại, dòng về `active`. Khi rollback hoặc rolling update, plugin tạm bị chặn trên các pod còn lại.

## Workspace

`d.Workspace` là thư mục riêng của plugin (mode 0700, quota, TTL, dọn định kỳ). Bố cục trên đĩa: `<plugins.workspace.dir>/webkit-workspaces/<deployment>/<plugin>`; thư mục deployment có file `.webkit-workspace`, và app từ chối khởi động nếu `dir` chứa dữ liệu không do webkit tạo. Khóa cấu hình: `plugins.workspace.dir`, `deployment` (mặc định suy từ `app.name`), `quota_mb` (256), `max_file_mb`, `ttl` (1h), `cleanup_interval` (10m). Thư mục plugin bị xóa khi plugin không `active` hoặc không còn trong bản build. Hai pod dùng chung một volume cùng deployment thì chung thư mục plugin và chung các lần xóa: dùng một volume cho mỗi pod ([runbook 2.0b](../../runbook.md)). Nguồn: [workspace.go](../../../go/internal/platform/workspace/workspace.go), [wirePluginWorkspace](../../../go/webkit/plugins.go).
