# Gọi HTTP ra ngoài

Plugin **không** dùng `http.DefaultClient` hay `http.Client` tự tạo. Có hai đường:

- `Deps.HTTP`: host do manifest khai, plugin tự lo xác thực.
- `Deps.Integrations`: host và credential do người vận hành cấu hình, plugin không thấy secret. Dùng cho hệ thống nội bộ.

## `Deps.HTTP`

```yaml
capabilities:
  egress:
    - {host: api.example.com}            # cổng mặc định 443
    - {host: "*.example.net", ports: [443, 8443]}
  secrets: [WEBKIT_PLUGIN_BILLING_API_KEY]
```

```go
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
	Get(url string) (*http.Response, error)
	Head(url string) (*http.Response, error)
	Post(url, contentType string, body io.Reader) (*http.Response, error)
	PostForm(url string, data url.Values) (*http.Response, error)
	StdClient() *http.Client // cho thư viện cần *http.Client, vẫn qua transport được canh
}

req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.example.com/v1/items", nil)
req.Header.Set("Authorization", "Bearer "+key)
res, err := d.HTTP.Do(req)
if err != nil {
	return err
}
defer res.Body.Close()
```

Giới hạn: timeout 30s, response tối đa 10 MiB, tối đa 5 lần redirect và mỗi chặng được kiểm lại, không dùng proxy từ môi trường. Địa chỉ nội bộ và loopback bị chặn trừ host là `localhost`, `*.svc`, `*.cluster.local`; metadata của cloud luôn bị chặn.

Bị từ chối thì `Do` trả `*url.Error` (kiểu lỗi nằm trong gói nội bộ, plugin không `errors.Is` được). Coi mọi lỗi mạng là lỗi tạm thời và thử lại từ [job](jobs.md).

## Integration

```yaml
# plugin.yaml
capabilities:
  integrations: [company_erp]
```

```go
client, err := d.Integrations.Client("company_erp")
req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://erp.company.internal/api/orders", nil)
res, err := client.Do(req) // credential được transport gắn
```

Người vận hành khai `plugins.integrations.company_erp` trong `webkit.yaml` (hosts, auth, timeout) và super admin duyệt chính sách đó riêng. Xem [Integration profiles](../../en/guides/plugin-security-rules.md#integration-profiles). Lỗi: `module.ErrIntegrationNotDeclared`, `module.ErrIntegrationUnavailable`.

## Quy tắc

- Không gọi HTTP trong transaction.
- `Get`, `Post`… không nhận `ctx`. Dùng `Do` với `http.NewRequestWithContext` để huỷ được; đóng body.
- Retry phải idempotent với phía bên kia (gửi khoá chống lặp).
- Đừng log header `Authorization` hay body chứa PII.
- URL do người dùng nhập vẫn phải nằm trong allowlist; `httpx.ValidateURL` chỉ kiểm hình thức.

## Test

Tiêm `HTTP` giả: `module.NewHTTPClient(&http.Client{Transport: fake})` qua `app.SetDeps`. `moduletest` có fake `Integrations`.

## Nguồn

[`deps.go`](../../../go/module/deps.go), [egress](../../en/guides/plugin-isolation.md#egress-depshttp), [`egress.go`](../../../go/internal/platform/pluginiso/egress.go).
