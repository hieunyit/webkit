package sso

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// The sign-in page shows the environment badge before there is a session, so the public SSO configuration carries
// app.deploy_env (GET /meta needs a session) also when SSO is off.
func TestBase_PublicConfigCarriesDeployEnv(t *testing.T) {
	for _, env := range []string{"staging", ""} {
		m := &Module{cfg: Config{Mode: "off", DeployEnv: env}}
		rec := httptest.NewRecorder()
		m.providers(rec, httptest.NewRequest("GET", "/api/v1/auth/sso/providers", nil))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got, present := out["deploy_env"]
		if out["mode"] != "off" || present != (env != "") || (present && got != env) {
			t.Errorf("env %q: %s", env, rec.Body)
		}
	}
}

func TestBase_PublicConfigCarriesBrand(t *testing.T) {
	m := &Module{cfg: Config{Mode: "off", AppName: "Webkit App", BrandLogo: "/brand/logo.svg", BrandPrimary: "#2563eb"}}
	rec := httptest.NewRecorder()
	m.providers(rec, httptest.NewRequest("GET", "/api/v1/auth/sso/providers", nil))
	var out struct {
		Brand map[string]string `json:"brand"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Brand["name"] != "Webkit App" || out.Brand["logo"] != "/brand/logo.svg" || out.Brand["primary"] != "#2563eb" {
		t.Fatalf("brand = %+v", out.Brand)
	}
}
