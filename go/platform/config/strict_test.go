package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func warningsByKey(c *Config) map[string]Warning {
	m := map[string]Warning{}
	for _, w := range c.Warnings() {
		m[w.Key] = w
	}
	return m
}

func TestCOR07_UnknownDeadAndUnparsableValues(t *testing.T) {
	t.Setenv("WEBKIT_CONFIG_STRICT", "false") // COR-14: the logged-only behaviour is the opt-out
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db/webkit?sslmode=disable")
	t.Setenv("WEBKIT_POLICIES_SESSION_IDLE", "half an hour")
	t.Setenv("WEBKIT_APP_BASEURL", "hunter2-not-to-be-logged")
	c := writeCfg(t, `app: {name: Demo, base_url: "http://localhost:8080", deploy_env: dev}
http:
  max_body_byte: 10
  max_body_bytes: 2048
limits:
  import_max_rows: abc
features:
  inbox: maybe
seed:
  roles: admin
`)
	if c.Limits.ImportMaxRows != 5000 || c.Policies.SessionIdle.Minutes() != 30 || !c.Features["inbox"] {
		t.Fatalf("defaults must still apply: %d %v", c.Limits.ImportMaxRows, c.Policies.SessionIdle)
	}
	got := warningsByKey(c)
	for key, want := range map[string]string{
		"http.max_body_byte":     "did you mean",
		"http.max_body_bytes":    "no effect",
		"seed.roles":             "no effect",
		"limits.import_max_rows": "not a valid int",
		"features.inbox":         "not a valid bool",
		"policies.session_idle":  "not a valid duration",
		"WEBKIT_APP_BASEURL":     "did you mean WEBKIT_APP_BASE_URL",
	} {
		if !strings.Contains(got[key].Message, want) {
			t.Errorf("%s: want %q, got %q", key, want, got[key].Message)
		}
	}
	if len(got) != 7 {
		t.Errorf("warnings = %v", got)
	}
	if got["limits.import_max_rows"].Line != 6 || got["policies.session_idle"].Line != 0 {
		t.Errorf("lines: %+v %+v", got["limits.import_max_rows"], got["policies.session_idle"])
	}
	out := captureDefaultLog(t)
	if err := c.Validate(); err != nil {
		t.Fatalf("warnings must not fail the start: %v", err)
	}
	for key := range got {
		if !strings.Contains(out.String(), key) {
			t.Errorf("log does not name %s", key)
		}
	}
	for _, secret := range []string{"hunter2", "half an hour", "u:p@db"} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("a configured value is logged: %q", secret)
		}
	}
}

func TestCOR07_WarnUnknownOff(t *testing.T) {
	t.Setenv("WEBKIT_CONFIG_WARN_UNKNOWN", "false")
	t.Setenv("WEBKIT_NOPE", "1")
	c := writeCfg(t, "nope: 1\nlimits: {import_max_rows: abc}\n")
	got := warningsByKey(c)
	if len(got) != 1 || got["limits.import_max_rows"].Key == "" {
		t.Fatalf("warnings = %v", got)
	}
}

// Names the operator, a module, a plugin or the platform chooses are not unknown.
func TestCOR07_KnownNamesAreQuiet(t *testing.T) {
	for _, e := range []string{"WEBKIT_TLS_CERT_FILE", "WEBKIT_TLS_KEY_FILE", "WEBKIT_MACHINE_CA_FILE", "WEBKIT_MACHINE_CA_KEY_FILE",
		"WEBKIT_SSO_CORP_IDP_CLIENT_KEY", "WEBKIT_PLUGIN_CRM_TOKEN", "WEBKIT_MODULES_BILLING_LIMIT", "WEBKIT_ERP_CREDENTIAL",
		"WEBKIT_SIEM_AUTH", "WEBKIT_SERVICE_HOST", "WEBKIT_PORT_8080_TCP_ADDR", "WEBKIT_SERVICE_PORT_HTTP", "WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS",
		"WEBKIT_STORAGE_S3_ACCESS_KEY_ID", "WEBKIT_CONFIG", "WEBKIT_WEB_DIR"} {
		t.Setenv(e, "")
	}
	c := writeCfg(t, `tls: {cert_file: "", key_file: ""}
machine_ca: {file: "", key_file: ""}
modules: {billing: {limit: 1}}
features: {my_flag: true}
audit: {forward_auth_env: WEBKIT_SIEM_AUTH}
plugins:
  integrations:
    erp: {hosts: [{host: erp.example.com}], auth: {type: bearer, secret_ref: WEBKIT_ERP_CREDENTIAL}}
seed: {roles: ""}
observability: {tracing: {enabled: false, endpoint: ""}}
`)
	if got := c.Warnings(); len(got) != 0 {
		t.Fatalf("warnings = %v", got)
	}
}

// The configurations shipped with the repository, and the variables its deploy files set, are all recognised.
func TestCOR07_ShippedConfigsAreQuiet(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	read := func(p string) []byte {
		b, err := os.ReadFile(filepath.Join(root, p))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	envRe := regexp.MustCompile(`WEBKIT_[A-Z0-9_]*[A-Z0-9]\b`)
	for _, p := range []string{"docker-compose.yml", "deploy/helm/webkit/values.yaml", "deploy/helm/webkit/templates/deployment.yaml"} {
		for _, name := range envRe.FindAllString(string(read(p)), -1) {
			t.Setenv(name, "")
		}
	}
	var values struct {
		Config yaml.Node `yaml:"config"`
	}
	if err := yaml.Unmarshal(read("deploy/helm/webkit/values.yaml"), &values); err != nil {
		t.Fatal(err)
	}
	helm, err := yaml.Marshal(&values.Config)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"webkit.yaml": read("webkit.yaml"), "webkit.image.yaml": read("deploy/webkit.image.yaml"), "helm values": helm} {
		if got := writeCfg(t, string(body)).Warnings(); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestCOR07_RegistryMatchesCode(t *testing.T) {
	specs := map[string]KeySpec{}
	for _, k := range Registry() {
		if _, dup := specs[k.Key]; dup {
			t.Errorf("%s registered twice", k.Key)
		}
		specs[k.Key] = k
	}
	call := regexp.MustCompile(`\b(?:(?:c|cfg|root)\.(String|Bool|Int|Duration|List|Feature)|(mb))\("([a-z0-9_.]+)"`)
	kinds := map[string]string{"String": KindString, "Bool": KindBool, "Int": KindInt, "Duration": KindDuration, "List": KindList, "Feature": KindBool, "mb": KindInt}
	var source strings.Builder
	err := filepath.WalkDir(filepath.Join("..", ".."), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || d.Name() == "keys.go" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		source.Write(b)
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			method, key := m[1]+m[2], m[3]
			if key == "features." || specs[key].Status == KeyDead { // populate keeps the Config fields of dead keys
				continue
			}
			if method == "Feature" {
				key = "features." + key
			}
			k, ok := specs[key]
			// observability.tracing is a bool or an endpoint.
			if !ok || k.Status != KeyActive {
				t.Errorf("%s reads %q, which has no active row in keys.go", p, key)
			} else if k.Kind != kinds[method] && key != "observability.tracing" {
				t.Errorf("%s reads %q as %s, registered as %s", p, key, kinds[method], k.Kind)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Read with os.Getenv, or (sso.providers) decoded from the YAML directly.
	noCall := []string{"sso.providers", "db.privacy_url", "keys.audit_hmac_previous", "storage.s3.access_key_id", "storage.s3.secret_access_key"}
	code := source.String()
	for key, k := range specs {
		if k.Status != KeyActive || strings.HasPrefix(key, "features.") || key == "config.warn_unknown" || slices.Contains(noCall, key) {
			continue
		}
		if !strings.Contains(code, `"`+key+`"`) {
			t.Errorf("%s is registered and nothing reads it", key)
		}
	}
}
