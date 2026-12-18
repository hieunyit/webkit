# Duyệt capability lần cài đầu, trạng thái plugin và workspace

Mỗi plugin có một dòng trong `core.plugins` (`state`: `active`, `pending_approval`, `failed`, `tripped`, `missing`; `enabled` là ý định của quản trị viên). Lõi đối chiếu bản build với dòng này khi khởi động ([`reconcile`](../../../go/internal/plugins/plugins.go)) và mọi pod nhận thay đổi qua `LISTEN webkit_plugins`.

## Duyệt khi cài và khi nâng cấp

- **Cài lần đầu, plugin `isolated`**: bản deploy là bản duyệt (dòng mới có đúng capability của manifest), kể cả khi `approval_mode: git` mà chưa có snapshot (điểm chủ dự án còn để mở: `docs/architecture/v2-open-decisions.md` A2.1).
- **Cài lần đầu, plugin `trusted`**: chỉ snapshot Git khớp (`plugins.capabilities.json`, CODEOWNERS) mới duyệt. Không có thì `pending_approval`, tập được duyệt rỗng, plugin chạy tách biệt cho tới khi deploy mang snapshot khớp. Admin không duyệt trusted qua UI (`409 capability_not_approved`).
- **Nâng cấp** đổi hash capability: `pending_approval`, quyền hiệu lực là giao của bản duyệt cũ và manifest mới, cho tới khi duyệt (UI với isolated, hoặc snapshot Git khớp).
- Dòng `core.plugins` thiếu nghĩa là bản duyệt rỗng; DB không cấp gì cho role plugin đó.
- Khóa `plugins.approval.dev_auto_approve` **chưa có** trên master (có trên nhánh `fix/plugin-lifecycle-consistency`, chưa merge). Đừng dùng hay trích dẫn nó khi chưa kiểm tra `webkit.yaml` và `go/webkit/plugin_approval.go` của bản đang làm việc.

Chi tiết: [hướng dẫn plugin](../../guides/plugins.md) mục Approval mode, [quyết định A2](../../DECISIONS.md) và `TestA2_*` trong [go/webkit](../../../go/webkit/a2_bootstrap_test.go).

## Nhiều replica

`Prepare`/`Sync` lấy cùng khóa dòng `core.locks plugins.sync`, nên pod khởi động cùng lúc chỉ ghi một lần. Pod có bản build **thiếu** plugin đánh dấu dòng của plugin đó là `missing` cho cả cụm (không xóa dòng, bản duyệt hay dữ liệu); khi pod có plugin khởi động lại, dòng về `active`. Khi rollback hoặc rolling update, plugin tạm bị chặn trên các pod còn lại.

## Workspace

`d.Workspace` là thư mục riêng của plugin (mode 0700, quota, TTL, dọn định kỳ). Bố cục trên đĩa: `<plugins.workspace.dir>/webkit-workspaces/<deployment>/<plugin>`; thư mục deployment có file `.webkit-workspace`, và app từ chối khởi động nếu `dir` chứa dữ liệu không do webkit tạo. Khóa cấu hình: `plugins.workspace.dir`, `deployment` (mặc định suy từ `app.name`), `quota_mb` (256), `max_file_mb`, `ttl` (1h), `cleanup_interval` (10m). Thư mục plugin bị xóa khi plugin không `active` hoặc không còn trong bản build. Hai pod dùng chung một volume cùng deployment thì chung thư mục plugin và chung các lần xóa: dùng một volume cho mỗi pod ([runbook 2.0b](../../runbook.md)). Nguồn: [workspace.go](../../../go/internal/platform/workspace/workspace.go), [wirePluginWorkspace](../../../go/webkit/plugins.go).
