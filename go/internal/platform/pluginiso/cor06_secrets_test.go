package pluginiso_test

import (
	"errors"
	"testing"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/module"
)

// COR-06 (N-11): with plugins inv and inv_x, inv cannot read inv_x's variables, its DB credentials above all, even
// when its (approved) capabilities list them; inv_x and unrelated ids are not affected.
func TestCOR06_SecretsOfLongerPluginIDRefused(t *testing.T) {
	env := map[string]string{
		"WEBKIT_PLUGIN_INV_TOKEN": "inv", "WEBKIT_PLUGIN_INV_X_TOKEN": "inv_x",
		"WEBKIT_PLUGIN_INV_X_DB_PASSWORD": "pw", "WEBKIT_PLUGIN_INV_X_DB_URL": "postgres://inv_x",
		"WEBKIT_PLUGIN_INVX_TOKEN": "invx",
	}
	ids := func() []string { return []string{"inv", "inv_x", "invx"} }
	getenv := func(k string) string { return env[k] }
	inv := pluginiso.Secrets{ID: "inv", Getenv: getenv, PluginIDs: ids, Declared: []string{"WEBKIT_PLUGIN_INV_TOKEN",
		"WEBKIT_PLUGIN_INV_X_TOKEN", "WEBKIT_PLUGIN_INV_X_DB_PASSWORD", "WEBKIT_PLUGIN_INV_X_DB_URL"}}
	for _, name := range []string{"WEBKIT_PLUGIN_INV_X_TOKEN", "X_TOKEN", "WEBKIT_PLUGIN_INV_X_DB_PASSWORD", "X_DB_URL"} {
		if v, err := inv.Get(name); !errors.Is(err, module.ErrSecretNotDeclared) || v != "" {
			t.Errorf("inv read %s: %q %v", name, v, err)
		}
	}
	if v, err := inv.Get("TOKEN"); err != nil || v != "inv" {
		t.Errorf("inv own secret: %q %v", v, err)
	}
	// Without the plugin list the DB credential shape is still refused.
	inv.PluginIDs = nil
	if _, err := inv.Get("WEBKIT_PLUGIN_INV_X_DB_PASSWORD"); !errors.Is(err, module.ErrSecretNotDeclared) {
		t.Errorf("DB credential without plugin list: %v", err)
	}

	invX := pluginiso.Secrets{ID: "inv_x", Getenv: getenv, PluginIDs: ids, Declared: []string{"WEBKIT_PLUGIN_INV_X_TOKEN"}}
	if v, err := invX.Get("TOKEN"); err != nil || v != "inv_x" {
		t.Errorf("inv_x own secret: %q %v", v, err)
	}
	invx := pluginiso.Secrets{ID: "invx", Getenv: getenv, PluginIDs: ids, Declared: []string{"WEBKIT_PLUGIN_INVX_TOKEN"}}
	if v, err := invx.Get("TOKEN"); err != nil || v != "invx" {
		t.Errorf("unrelated id: %q %v", v, err)
	}
	if got := pluginiso.EnvOwner("WEBKIT_PLUGIN_INV_X_TOKEN", ids()); got != "inv_x" {
		t.Errorf("EnvOwner = %q", got)
	}
}
