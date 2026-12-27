# Config, settings và secrets

Ba nơi cho ba loại giá trị. Đừng đọc `os.Getenv` trong plugin: `check` từ chối.

| Loại | Dùng | Ai đổi |
|---|---|---|
| Cấu hình khi khởi động | `Deps.Config` | người vận hành (YAML, env) |
| Cài đặt đổi lúc chạy | `Deps.Settings` | quản trị trên UI |
| Bí mật | `Deps.Secrets` | người vận hành (env) |

## Config

```go
type Config struct {
	SearchLimit int `json:"search_limit"`
}

func (m *InventoryModule) Init(_ context.Context, d module.Deps) error {
	m.cfg = Config{SearchLimit: 10} // mặc định
	if d.Config != nil {
		if err := d.Config.Decode(&m.cfg); err != nil {
			return err
		}
	}
	if m.cfg.SearchLimit < 1 || m.cfg.SearchLimit > 50 {
		return fmt.Errorf("modules.inventory.search_limit must be 1-50, got %d", m.cfg.SearchLimit)
	}
	return nil
}
```

Đọc `modules.<name>.*` trong `webkit.yaml`, hoặc env `WEBKIT_MODULES_<NAME>_<KEY>` (env thắng, không cần placeholder). Chuỗi env được đổi sang số, bool, `time.Duration`, `[]string`. Key YAML lạ là lỗi. Cũng có `String(key, def)`, `Bool`, `Int`. Kiểm giá trị ngay trong `Init` và trả lỗi.

## Settings

```go
func (*InventoryModule) Settings() []module.SettingDef {
	return []module.SettingDef{{
		Key:     "inventory.low_stock_threshold",
		Label:   module.I18n{"vi": "Ngưỡng cảnh báo", "en": "Low stock threshold"},
		Schema:  []byte(`{"type":"integer","minimum":0}`),
		Default: []byte(`10`),
	}}
}

var n int
err := m.deps.Settings.GetInto(ctx, "inventory.low_stock_threshold", &n)
```

`Get` trả giá trị đã lưu, hoặc `Default` (rỗng thì `{}`). Key chưa đăng ký: `module.ErrNotFound`. Plugin chỉ đọc được key của mình hoặc key khai ở `capabilities.settings`; khác trả `*module.PermissionError`.

Quản trị: `GET` và `PATCH /plugins/{id}/settings` (merge-patch, `If-Match`, phiên đã nâng quyền). Giá trị được validate theo `Schema`. Field đánh dấu `x-secret`, `writeOnly` hoặc `format: password` chỉ nhận từ env, không lưu trong database.

Đọc setting khi cần dùng; đừng cache trong `Init`.

## Secrets

```yaml
capabilities:
  secrets: [WEBKIT_PLUGIN_BILLING_API_KEY]
```

```go
key, err := d.Secrets.Get("API_KEY") // hoặc tên đầy đủ
```

Tên là `WEBKIT_PLUGIN_<ID>_<TÊN>`, chữ hoa. Chưa khai: `module.ErrSecretNotDeclared`. Chưa đặt env: chuỗi rỗng, không lỗi, nên phải tự kiểm. Tên kết thúc `_DB_PASSWORD` hoặc `_DB_URL` bị từ chối. Không log, không đưa vào audit, payload job hay response.

Gọi API ngoài bằng credential do core giữ thì dùng [integration](http-egress.md), plugin không thấy secret.

## Test

`app.SetDeps` hoặc [`moduletest`](testing.md) với `moduletest.NewConfig`. Test giá trị sai làm `Init` lỗi và secret rỗng.

## Nguồn

[`deps.go`](../../../go/module/deps.go), [`config.go`](../../../go/platform/config/config.go), [`seal.go`](../../../go/internal/plugins/seal.go), [secrets](../../en/guides/plugin-isolation.md#secrets-depssecrets).
