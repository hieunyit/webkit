# `go/platform/config`

Tier: stable. Nguồn: [config.go](../../../../go/platform/config/config.go). Test: [config_test.go](../../../../go/platform/config/config_test.go), [example_test.go](../../../../go/platform/config/example_test.go). Danh sách mọi key: [config.md](../config.md).

Module thường chỉ cần `module.Deps.Config` (`ConfigSection`). `cmd/server` dùng `webkit.MustLoadConfig()`.

Thứ tự ưu tiên: mặc định < `webkit.yaml` < env `WEBKIT_<KEY>`. Khoá bí mật nằm trong YAML làm `Load` lỗi.

## API

```go
func Load(path string) (*Config, error) // file không tồn tại là hợp lệ
func MustLoad() *Config                 // $WEBKIT_CONFIG hoặc ./webkit.yaml; lỗi thì thoát
func (c *Config) Validate() error       // key bắt buộc, ràng buộc; *ValidationError liệt kê mọi lỗi
func (c *Config) Warnings() []Warning   // key lạ, key chết, giá trị sai kiểu
func (c *Config) String(key, def string) string // cùng kiểu: Bool, Int, Duration, List, Feature
func (c *Config) Section(name string) *Section  // view của modules.<name>.*
func (s *Section) Decode(into any) error        // theo tag json, nghiêm
func (c *Config) Env() DeployEnv                // IsProduction(), IsDev()
```

`Load` không gọi `Validate`; `App.Start` và `serve` gọi. `config.strict` mặc định `true` nên mọi warning thành lỗi validate.

`app.deploy_env` không nhận ra được thì `Load` lỗi; `IsProductionEnv` coi giá trị lạ là production.

## Cấu hình module

```go
type Config struct {
	SearchLimit int `json:"search_limit"`
}

cfg := Config{SearchLimit: 10} // mặc định đặt trước khi Decode
if d.Config != nil {
	if err := d.Config.Decode(&cfg); err != nil {
		return err
	}
}
```

- `Decode` từ chối khoá YAML lạ trong section.
- Có thể đặt chỉ bằng env, không cần khai trong YAML: `WEBKIT_MODULES_<NAME>_<FIELD>`; struct lồng nối thêm `_<SUBFIELD>`. Chuỗi env được đổi sang kiểu của trường (`"30s"`, `"a,b"`).
- `String`/`Bool`/`Int` của section trả mặc định khi thiếu hoặc sai kiểu.

## Bẫy

`Config{}` tạo tay trong test chưa qua `Load`: `Loaded()` trả `false` và `Env()` là `""` (không phải production, không phải dev).
