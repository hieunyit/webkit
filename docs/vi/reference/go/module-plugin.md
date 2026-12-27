# `go/module`: plugin và manifest

Plugin là `Module` có thêm manifest:

```go
type Plugin interface {
	Module
	Manifest() []byte // raw plugin.yaml, go:embed
}
```

Đăng ký bằng `App.UsePlugin`. Lõi chặn route, job, event và extension theo trạng thái (`enabled`, `disabled`, `failed`, `tripped`, `missing`, `pending_approval`). Lúc khởi động, mọi thứ plugin đăng ký phải nằm trong `capabilities`, nếu không plugin bị `failed`. Hướng dẫn: [plugins](../../../en/guides/plugins.md), [plugin-isolation](../../../en/guides/plugin-isolation.md). Nguồn: [plugin.go](../../../../go/module/plugin.go). Mẫu: [plugin.yaml của inventory](../../../../plugins/inventory/plugin.yaml).

## Đọc và kiểm manifest

```go
func ParseManifest(raw []byte) (*PluginManifest, error)
```

Parse nghiêm (khoá lạ là lỗi), điền mặc định (`routes` = `["/<id>"]`, `constructor` = `New`, `frontend.entry` = `frontend/index.ts`) rồi `Validate`.

```go
m, err := module.ParseManifest(raw)
// m.Capabilities.Routes == [/notes], m.EffectiveIsolation() == "isolated", m.EffectiveTier() == "standard"
```

## Luật chính

- `id` không được trùng tên lõi (`IsReservedPluginName`) và không kết thúc bằng `_api`. `name` cần cả `vi` và `en`. `version` là semver.
- `capabilities.permissions` bắt đầu bằng `<id>:` hoặc resource đã khai; `audit_actions`, `events_publish`, `jobs`, `settings` bắt đầu bằng `<id>.` hoặc resource đã khai.
- `public_routes` bắt buộc có `reason`. `egress.host` là tên DNS, không phải IP. `secrets` bắt đầu bằng `WEBKIT_PLUGIN_<ID>_`.
- `isolation`: `isolated` (mặc định, role và pool riêng), `trusted` (role lõi; bắt buộc `approval_mode: git`), `remote` (chưa chạy được trong bản này).
- `tier`: `light`, `standard` (mặc định), `heavy`. `limits` vượt trần lõi bị cắt về trần.
- `ApprovalHash()` băm capabilities cùng các trường liên quan bảo mật (kể cả `dependencies`). Đổi chúng thì plugin chờ duyệt lại.

## Hỏi capability

```go
func (c Capabilities) Has(name string) bool            // "permissions:note:read", "notify"
func (c Capabilities) AllowsRoute(path string) bool
func MatchCapability(patterns []string, value string) bool // chính xác, "*", hoặc tiền tố "a.*" / "a:*"
```

`ParseSemverRange(s)` đọc `webkit_compat`; `SemverRange.Contains(v)` coi phiên bản không parse được (ví dụ `dev`) là khớp. `Capabilities.Hash()` và `Canonical()` dùng cho việc duyệt.
