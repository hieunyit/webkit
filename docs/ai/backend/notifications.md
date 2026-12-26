# Thông báo tới người dùng

Dùng `Deps.Notify` để gửi inbox và email cho **một người dùng**. Thông báo tức thời trên trang sau khi bấm nút là [Toast](../../../web/packages/webkit-ui/src/components/Toast.tsx), không dùng API này.

## API

```go
type Notifier interface {
	Send(ctx context.Context, tx pgx.Tx, n module.Notification) error
}
type Notification struct {
	UserID uuid.UUID
	Type   string      // "<id>.<việc>"
	Title  module.I18n // {"vi": "...", "en": "..."}
	Body   module.I18n
	Link   string      // path trong app: "/resources/<id>"
	Data   map[string]any
}
```

## Khai báo

```yaml
capabilities:
  notify: true
```

```go
module.Extensions{Notifications: []module.NotificationType{{
	Code:            "inventory.resource_expiring",
	Label:           module.I18n{"vi": "Tài nguyên sắp hết hạn", "en": "Resource expiring"},
	DefaultChannels: []string{"in_app", "email"},
}}}
```

Khai loại để người dùng bật tắt từng kênh ở trang tuỳ chọn.

## Gửi

```go
err := m.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
	return m.deps.Notify.Send(ctx, tx, module.Notification{
		UserID: owner, Type: "inventory.resource_expiring",
		Title: module.I18n{"vi": "Sắp hết hạn", "en": "Expiring soon"},
		Body:  module.I18n{"vi": "Tài nguyên pg-01 hết hạn trong 7 ngày.", "en": "Resource pg-01 expires in 7 days."},
		Link:  "/resources/" + id.String(),
	})
})
```

Gửi cho nhiều người: lặp trong [job](jobs.md), lấy người nhận từ [Directory](directory.md).

## Hành vi

- Kênh theo tuỳ chọn của người dùng. Email chỉ gửi khi có SMTP (`core.smtp.host` hoặc `WEBKIT_SMTP_URL`); không có thì chỉ inbox, không lỗi. Ngôn ngữ theo người nhận, mặc định `vi`. Link thành URL đầy đủ theo `app.base_url`.
- Plugin cách ly: `Send` xếp hàng một job `notify.plugin_send` trong core, nên thông báo đến sau commit, không đồng bộ.
- Giới hạn mặc định 120 thông báo mỗi phút mỗi plugin.
- Người nhận phải là user đang hoạt động.

## Lỗi (plugin)

| Tình huống | Kết quả |
|---|---|
| Chưa khai hoặc chưa duyệt `notify` | `*module.PermissionError` (403) |
| `Type` không bắt đầu bằng `<id>.` | `*module.PermissionError` |
| `Link` tuyệt đối, bắt đầu `//`, có `\` hoặc khoảng trắng | lỗi |
| Vượt giới hạn, người nhận không hoạt động, payload quá lớn | lỗi database; tx rollback |

Thông báo không bắt buộc thì gửi từ job, để lỗi không rollback nghiệp vụ.

## Test

Tiêm `Notifier` giả qua `app.SetDeps` và kiểm `UserID`, `Type`, `Link`. Kiểm không gửi khi thao tác bị từ chối.

## Sai lầm hay gặp

- Thiếu `vi` hoặc `en`.
- Đưa dữ liệu nhạy cảm vào nội dung email.
- Gửi trong vòng lặp request cho hàng nghìn người.

## Nguồn

[`deps.go`](../../../go/module/deps.go), [`notify.go`](../../../go/internal/core/notify/notify.go), [`pluginiso/deps.go`](../../../go/internal/platform/pluginiso/deps.go), [loại thông báo của inventory](../../../plugins/inventory/backend/module.go).
