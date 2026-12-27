package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// docs/vi/reference/config.md is generated from Registry() (DOCP-04). go test fails when the committed file differs;
// `make gen-config-docs` (WEBKIT_CONFIG_DOC_UPDATE=1) rewrites it.

var configDocPath = filepath.Join("..", "..", "..", "docs", "reference", "config.md")

// What the registry does not record. Keep in step with Validate and the component that reads the key.
var (
	configDocRequired = map[string]string{
		"app.name":            "luôn",
		"app.base_url":        "luôn",
		"db.url":              "luôn (`migrate` và `partitions` nhận `db.migrate_url` thay thế; `migrate --plugin-sql` không cần)",
		"redis.url":           "khi `serve`",
		"keys.totp":           "khi `serve`",
		"keys.csrf":           "khi `serve`",
		"keys.page_token":     "production",
		"keys.sso_cookie":     "khi bật SSO",
		"keys.audit_hmac":     "khi `audit.tamper_evidence` khác `none`",
		"tls.cert_file":       "khi đặt một trong bốn khoá TLS máy",
		"tls.key_file":        "khi đặt một trong bốn khoá TLS máy",
		"machine_ca.file":     "khi đặt một trong bốn khoá TLS máy",
		"machine_ca.key_file": "khi đặt một trong bốn khoá TLS máy",
	}
	// Defaults the code computes, so KeySpec.Default is empty.
	configDocComputed = map[string]string{
		"api.validate_requests":        "`log` ở production, `enforce` ở nơi khác",
		"app.token_prefix":             "3 chữ cái đầu của `app.name`",
		"limits.upload_max_mb":         "max(10, `limits.import_max_mb`)",
		"plugins.workspace.deployment": "dẫn xuất từ `app.name`",
		"plugins.workspace.dir":        "`<TMPDIR>/webkit-plugin-workspaces`",
		"redis.prefix":                 "`wk:<app.name>:<app.deploy_env>:`",
	}
	configDocYAMLOnly     = []string{"sso.providers"} // decoded from the YAML, an env variable has no effect
	configDocExperimental = []string{"tls.cert_file", "tls.key_file", "machine_ca.file", "machine_ca.key_file"}
)

const configDocHeader = `<!-- Code generated from go/platform/config/keys.go by "make gen-config-docs". DO NOT EDIT. -->

# Tham chiếu cấu hình

Các key mà framework đọc từ ` + "`webkit.yaml`" + ` và từ biến môi trường. Thứ tự ưu tiên: mặc định, rồi ` + "`webkit.yaml`" + `, rồi env.

- Env của một key là ` + "`WEBKIT_<KEY>`" + `, viết hoa, dấu chấm đổi thành ` + "`_`" + `.
- Key ghi "env only" là bí mật: đặt nó trong ` + "`webkit.yaml`" + ` làm app từ chối khởi động.
- Kiểu ` + "`list`" + ` là danh sách YAML, hoặc chuỗi phân cách bằng dấu phẩy trong env. Kiểu ` + "`duration`" + ` viết như ` + "`30s`, `5m`, `12h`" + `.
- Cột "Bắt buộc" để trống nghĩa là key có thể bỏ qua.
- Key lạ, key chết, giá trị sai kiểu và ` + "`WEBKIT_KEYS_PAGE_TOKEN`" + ` ngắn làm app từ chối khởi động vì ` + "`config.strict`" + ` mặc định ` + "`true`" + `. Phạm vi: không kiểm key lạ và biến lạ dưới ` + "`modules.`, `features.`, `plugins.integrations.`, `sso.providers.`" + ` (cùng các tiền tố env tương ứng), và tắt hẳn phần này khi ` + "`config.warn_unknown: false`" + `; key chết chỉ bị báo khi có giá trị khác rỗng hoặc 0. ` + "`config.strict: false`" + ` chỉ ghi cảnh báo, dùng tạm trong giai đoạn chuyển ([runbook](../runbook.md)); riêng ở production, khoá page token ngắn vẫn làm app từ chối khởi động.

## Key
`

func renderConfigDoc() string {
	cell := strings.NewReplacer("|", `\|`, "<", `\<`, "*", `\*`).Replace
	var b strings.Builder
	b.WriteString(configDocHeader)

	// Group by the first segment; keys without a dot share the first table.
	groups := map[string][]KeySpec{}
	var names []string
	var dead []KeySpec
	for _, k := range Registry() {
		if k.Status == KeyDead {
			dead = append(dead, k)
			continue
		}
		g, _, nested := strings.Cut(k.Key, ".")
		if !nested {
			g = ""
		}
		if _, ok := groups[g]; !ok {
			names = append(names, g)
		}
		groups[g] = append(groups[g], k)
	}
	slices.Sort(names)
	for _, g := range names {
		title := g
		if g == "" {
			title = "chung"
		}
		fmt.Fprintf(&b, "\n### %s\n\n| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |\n|---|---|---|---|---|---|\n", title)
		for _, k := range groups[g] {
			def := configDocComputed[k.Key]
			if k.Default != "" {
				def = "`" + strings.ReplaceAll(k.Default, "|", `\|`) + "`"
			}
			env := "`" + k.Env() + "`"
			if slices.Contains(configDocYAMLOnly, k.Key) {
				env = "chỉ `webkit.yaml`"
			}
			desc := cell(k.Desc)
			if slices.Contains(configDocExperimental, k.Key) {
				desc += " (thử nghiệm)"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", k.Key, env, k.Kind, def, configDocRequired[k.Key], desc)
		}
	}

	b.WriteString(`
## TLS trực tiếp và CA máy (thử nghiệm)

` + "`tls.cert_file`, `tls.key_file`, `machine_ca.file` và `machine_ca.key_file`" + ` phục vụ capability ` + "`machine_tx`" + `.

- Giá trị là đường dẫn tệp, không phải nội dung khoá.
- Đặt cả bốn hoặc bỏ cả bốn. Đặt một phần, hoặc trỏ tới tệp không đọc được, thì app từ chối khởi động.
- Bỏ cả bốn thì app giữ listener HTTP. Đặt cả bốn thì listener là HTTPS (TLS 1.3).

Cách triển khai: [human-transaction-authorization.md](../architecture/human-transaction-authorization.md#machine-enrollment-and-authorization). Nâng cấp: [upgrading.md](../guides/upgrading.md#migration-cần-chú-ý).

## Key được chấp nhận nhưng không có tác dụng

| Key | Env | Ghi chú |
|---|---|---|
`)
	for _, k := range dead {
		fmt.Fprintf(&b, "| `%s` | `%s` | %s |\n", k.Key, k.Env(), cell(k.Desc))
	}

	var provider []string
	for f := range reflect.TypeFor[SSOProviderConfig]().Fields() {
		provider = append(provider, "`"+f.Tag.Get("yaml")+"`")
	}
	b.WriteString(`
## Key có tên do bạn đặt

Các key này không nằm trong các bảng trên.

| Tiền tố | Dùng cho | Env |
|---|---|---|
| ` + "`modules.<name>.*`" + ` | Cấu hình riêng của module và dự án | ` + "`WEBKIT_MODULES_<NAME>_<KEY>`" + ` |
| ` + "`features.<name>`" + ` | Cờ tính năng của dự án (bool) | ` + "`WEBKIT_FEATURES_<NAME>`" + `, khi cờ đã có trong ` + "`webkit.yaml`" + ` |
| ` + "`plugins.integrations.<id>`" + ` | Hồ sơ tích hợp mà plugin được dùng | chỉ ` + "`webkit.yaml`" + ` |
| ` + "`sso.providers[]`" + ` | Nhà cung cấp danh tính, gồm các trường ` + strings.Join(provider, ", ") + ` | khoá bí mật của client: ` + "`WEBKIT_SSO_<ID>_CLIENT_KEY`" + ` |

Biến ` + "`WEBKIT_CONFIG`" + ` chọn tệp cấu hình (mặc định ` + "`./webkit.yaml`" + `).
`)
	return b.String()
}

func TestConfigReferenceUpToDate(t *testing.T) {
	known := map[string]KeySpec{}
	for _, k := range Registry() {
		known[k.Key] = k
		if k.Status == KeyActive && isSecretKey(k.Key) != strings.Contains(k.Desc, "(env only)") {
			t.Errorf("%s: the description says \"(env only)\" exactly when the key is a secret", k.Key)
		}
	}
	annotated := slices.Concat(configDocExperimental, configDocYAMLOnly)
	for k := range configDocRequired {
		annotated = append(annotated, k)
	}
	for k := range configDocComputed {
		annotated = append(annotated, k)
		if known[k].Default != "" {
			t.Errorf("%s has a registered default, drop it from configDocComputed", k)
		}
	}
	for _, k := range annotated {
		if _, ok := known[k]; !ok {
			t.Errorf("annotated key %s is not in the registry", k)
		}
	}

	want := renderConfigDoc()
	if os.Getenv("WEBKIT_CONFIG_DOC_UPDATE") == "1" {
		if err := os.MkdirAll(filepath.Dir(configDocPath), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configDocPath, []byte(want), 0o644); err != nil { // #nosec G306 -- a committed document
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(configDocPath)
	if err != nil {
		t.Fatalf("%v: run make gen-config-docs", err)
	}
	if string(got) != want {
		t.Fatal("docs/vi/reference/config.md is stale: run make gen-config-docs and commit the result")
	}
}
