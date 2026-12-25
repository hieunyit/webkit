package settings_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hieunyit/webkit/api"
	"github.com/hieunyit/webkit/go/internal/core/settings"
)

// S1: the setting keys of core and policies have precise schemas in api/core.openapi.yaml (Settings*/Settings*Patch)
// mirrored by the SettingDef schemas the handler checks itself. Every invalid patch is a 422 with the field pointer,
// both with runtime request validation (api.validate_requests=enforce, the spec) and without it (handler only), so the
// server is never laxer than the spec.
func TestS_SettingsSchemaInvalidPatch422(t *testing.T) {
	long := strings.Repeat("a", 501)
	cases := []struct {
		name, body, pointer string
	}{
		{"min_length below 8", `{"core":{"password_policy":{"min_length":7}}}`, "/core/password_policy/min_length"},
		{"min_length not integer", `{"core":{"password_policy":{"min_length":12.5}}}`, "/core/password_policy/min_length"},
		{"max_age_days above max", `{"core":{"password_policy":{"max_age_days":4000}}}`, "/core/password_policy/max_age_days"},
		{"idle timeout below 60", `{"core":{"session":{"idle_timeout_seconds":30}}}`, "/core/session/idle_timeout_seconds"},
		{"mfa_required removed (null)", `{"core":{"session":{"mfa_required":null}}}`, "/core/session/mfa_required"},
		{"mfa_required wrong type", `{"core":{"session":{"mfa_required":"no"}}}`, "/core/session/mfa_required"},
		{"smtp port out of range", `{"core":{"smtp":{"port":70000}}}`, "/core/smtp/port"},
		{"smtp tls_mode not in enum", `{"core":{"smtp":{"tls_mode":"ssl"}}}`, "/core/smtp/tls_mode"},
		{"smtp from not an email", `{"core":{"smtp":{"from":"not-an-email"}}}`, "/core/smtp/from"},
		{"smtp from with display name", `{"core":{"smtp":{"from":"Webkit <noreply@example.com>"}}}`, "/core/smtp/from"},
		{"smtp host not a hostname", `{"core":{"smtp":{"host":"bad host!"}}}`, "/core/smtp/host"},
		{"smtp host too long", `{"core":{"smtp":{"host":"` + strings.Repeat("a", 254) + `"}}}`, "/core/smtp/host"},
		{"smtp username too long", `{"core":{"smtp":{"username":"` + strings.Repeat("u", 257) + `"}}}`, "/core/smtp/username"},
		{"smtp password (SEC-06)", `{"core":{"smtp":{"password":"super-secret"}}}`, "/core/smtp/password"},
		{"smtp has_password is read-only", `{"core":{"smtp":{"has_password":true}}}`, "/core/smtp/has_password"},
		{"banner level not in enum", `{"core":{"banner":{"level":"fatal"}}}`, "/core/banner/level"},
		{"banner message too long", `{"core":{"banner":{"message":{"vi":"` + long + `"}}}}`, "/core/banner/message/vi"},
		{"banner message unknown locale", `{"core":{"banner":{"message":{"fr":"x"}}}}`, "/core/banner/message/fr"},
		{"maintenance enabled wrong type", `{"core":{"maintenance":{"enabled":"yes"}}}`, "/core/maintenance/enabled"},
		{"audit retention below 1", `{"core":{"audit":{"retention_months":0}}}`, "/core/audit/retention_months"},
		{"privacy unknown field", `{"core":{"privacy":{"extra":true}}}`, "/core/privacy/extra"},
		{"unknown core key", `{"core":{"theme":{}}}`, "/core/theme"},
		{"inactive_lock_days negative", `{"policies":{"inactive_lock_days":-1}}`, "/policies/inactive_lock_days"},
	}
	for _, mode := range []string{"enforce", "off"} {
		cfg := loadCfg(t, "app: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: production}\napi: {validate_requests: "+mode+"}\n")
		_, do := buildSettingsApp(t, cfg)
		tag := do(http.MethodGet, "/api/v1/settings", "", "").Header().Get("ETag")
		for _, tc := range cases {
			w := do(http.MethodPatch, "/api/v1/settings", tc.body, tag)
			if w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("%s/%s: want 422, got %d %s", mode, tc.name, w.Code, w.Body.String())
			}
			var p struct {
				Code   string `json:"code"`
				Errors []struct {
					Pointer string `json:"pointer"`
				} `json:"errors"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &p)
			found := false
			for _, e := range p.Errors {
				found = found || e.Pointer == tc.pointer
			}
			if p.Code != "validation_failed" || !found {
				t.Fatalf("%s/%s: want validation_failed at %s, got %s", mode, tc.name, tc.pointer, w.Body.String())
			}
			if bytes.Contains(w.Body.Bytes(), []byte("super-secret")) {
				t.Fatalf("%s/%s: secret echoed", mode, tc.name)
			}
		}
	}
}

// S1: valid values at the edges of the schema are accepted, the GET response matches the typed Settings schema
// (checked by the contract middleware) and never carries an SMTP password.
func TestS_SettingsSchemaValidPatch(t *testing.T) {
	cfg := loadCfg(t, "app: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: production}\n")
	_, do := buildSettingsApp(t, cfg)
	tag := do(http.MethodGet, "/api/v1/settings", "", "").Header().Get("ETag")
	body := `{"core":{"password_policy":{"min_length":128,"max_age_days":0},"session":{"idle_timeout_seconds":60,"absolute_timeout_seconds":604800},` +
		`"smtp":{"host":"mail.example.com","port":465,"username":"ops","from":"noreply@example.com","tls_mode":"tls"},` +
		`"banner":{"enabled":true,"level":"critical","message":{"vi":"` + strings.Repeat("ă", 500) + `"}},` +
		`"maintenance":{"enabled":false},"audit":{"retention_months":120}},"policies":{"inactive_lock_days":0}}`
	w := do(http.MethodPatch, "/api/v1/settings", body, tag)
	if w.Code != http.StatusOK {
		t.Fatalf("valid patch: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Sections struct {
			Core map[string]map[string]any `json:"core"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v (%s)", err, w.Body.String())
	}
	smtp := resp.Sections.Core["smtp"]
	if smtp["from"] != "noreply@example.com" || smtp["has_password"] != false {
		t.Fatalf("smtp: %+v", smtp)
	}
	if _, leaked := smtp["password"]; leaked {
		t.Fatal("password returned")
	}
	// Empty from (use the default sender) and empty host (use WEBKIT_SMTP_URL) stay valid.
	w2 := do(http.MethodPatch, "/api/v1/settings", `{"core":{"smtp":{"host":"","from":""}}}`, w.Header().Get("ETag"))
	if w2.Code != http.StatusOK {
		t.Fatalf("empty host/from: %d %s", w2.Code, w2.Body.String())
	}
	// Brand update via UI settings (name, base64 PNG logo, WCAG-compliant primary).
	w3 := do(http.MethodPatch, "/api/v1/settings",
		`{"core":{"brand":{"name":"Acme Hub","logo":"data:image/png;base64,iVBORw0KGgo=","primary":"#1d4ed8"}}}`,
		w2.Header().Get("ETag"))
	if w3.Code != http.StatusOK {
		t.Fatalf("brand patch: %d %s", w3.Code, w3.Body.String())
	}
	// Low contrast primary and XSS SVG data URI are rejected with 422.
	tag3 := w3.Header().Get("ETag")
	if wBad := do(http.MethodPatch, "/api/v1/settings", `{"core":{"brand":{"primary":"#e5e7eb"}}}`, tag3); wBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("low contrast brand primary: %d %s", wBad.Code, wBad.Body.String())
	}
	// <svg><script>alert(1)</script></svg>
	if wBad := do(http.MethodPatch, "/api/v1/settings", `{"core":{"brand":{"logo":"data:image/svg+xml;base64,PHN2Zz48c2NyaXB0PmFsZXJ0KDEpPC9zY3JpcHQ+PC9zdmc+"}}}`, tag3); wBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unsafe svg logo: %d %s", wBad.Code, wBad.Body.String())
	}
}

// S1: smtp.from of webkit.yaml may carry a display name; the initial core.smtp.from keeps the bare address so the
// GET response satisfies format: email.
func TestS_SettingsInitialSMTPFromBareAddress(t *testing.T) {
	cfg := loadCfg(t, "app: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: dev}\nsmtp: {from: \"Webkit <noreply@example.com>\"}\n")
	_, do := buildSettingsApp(t, cfg)
	w := do(http.MethodGet, "/api/v1/settings", "", "")
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"from":"noreply@example.com"`)) {
		t.Fatalf("GET: %d %s", w.Code, w.Body.String())
	}
}

// S1: the SettingDef schemas the handler enforces and the Settings* components of api/core.openapi.yaml must not drift:
// same fields, same required list (minus read-only fields), same type/enum/bounds/pattern/format per field.
func TestS_SettingsSchemaMatchesOpenAPI(t *testing.T) {
	var spec struct {
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(api.CoreSpec, &spec); err != nil {
		t.Fatal(err)
	}
	comp := func(name string) map[string]any {
		s, ok := spec.Components.Schemas[name]
		if !ok {
			t.Fatalf("components.schemas.%s missing", name)
		}
		if ref, ok := s["$ref"].(string); ok {
			return spec.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]
		}
		return s
	}
	// Normalize one field schema to the keywords both sides use.
	var norm func(v any) any
	norm = func(v any) any {
		m, ok := v.(map[string]any)
		if !ok {
			return v
		}
		if ref, ok := m["$ref"].(string); ok {
			return norm(comp(strings.TrimPrefix(ref, "#/components/schemas/")))
		}
		out := map[string]any{}
		for _, k := range []string{"type", "enum", "minimum", "maximum", "minLength", "maxLength", "pattern", "format", "required", "additionalProperties"} {
			if x, ok := m[k]; ok {
				out[k] = fmt.Sprint(x)
			}
		}
		if alts, ok := m["anyOf"].([]any); ok {
			var a []any
			for _, x := range alts {
				a = append(a, norm(x))
			}
			out["anyOf"] = a
		}
		if props, ok := m["properties"].(map[string]any); ok {
			p := map[string]any{}
			for k, x := range props {
				if xm, _ := x.(map[string]any); xm["readOnly"] == true {
					continue
				}
				p[k] = norm(x)
			}
			out["properties"] = p
		}
		return out
	}
	names := map[string]string{
		"core.brand":           "SettingsBrand",
		"core.password_policy": "SettingsPasswordPolicy", "core.session": "SettingsSession", "core.smtp": "SettingsSmtp",
		"core.banner": "SettingsBanner", "core.maintenance": "SettingsMaintenance", "core.audit": "SettingsAudit",
		"core.privacy": "SettingsPrivacy", "core.mcp": "SettingsMcp",
	}
	defs := settings.New().Settings()
	if len(defs) != len(names) {
		t.Fatalf("core settings %d, OpenAPI components %d: add the new key to api/core.openapi.yaml", len(defs), len(names))
	}
	for _, d := range defs {
		var goSch map[string]any
		if err := json.Unmarshal(d.Schema, &goSch); err != nil {
			t.Fatal(err)
		}
		oa := comp(names[d.Key])
		// The response schema also requires read-only fields (has_password); the setting itself does not store them.
		oaReq := []any{}
		props, _ := oa["properties"].(map[string]any)
		for _, r := range oa["required"].([]any) {
			if pm, _ := props[r.(string)].(map[string]any); pm["readOnly"] != true {
				oaReq = append(oaReq, r)
			}
		}
		oaCopy := map[string]any{}
		for k, v := range oa {
			oaCopy[k] = v
		}
		oaCopy["required"] = oaReq
		got, want := norm(goSch), norm(oaCopy)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s drifted from %s:\n go:      %v\n openapi: %v", d.Key, names[d.Key], got, want)
		}
		// The merge-patch variant has the same fields without required (at any depth) and without read-only ones, and
		// accepts null (RFC 7396: remove the stored value).
		patch := stripRequired(norm(comp(names[d.Key] + "Patch")))
		if m, ok := patch.(map[string]any); ok {
			if m["type"] != "[object null]" {
				t.Errorf("%sPatch type %v: it must accept null", names[d.Key], m["type"])
			}
			m["type"] = "object"
		}
		if fmt.Sprint(patch) != fmt.Sprint(stripRequired(want)) {
			t.Errorf("%sPatch drifted:\n patch: %v\n full:  %v", names[d.Key], patch, want)
		}
	}
}

func stripRequired(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, x := range m {
		if k == "required" {
			continue
		}
		if k == "properties" {
			p := map[string]any{}
			for pk, px := range x.(map[string]any) {
				p[pk] = stripRequired(px)
			}
			x = p
		}
		out[k] = x
	}
	return out
}
