package plugins

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

func cor06Manifest(id string, secrets ...string) string {
	return "id: " + id + "\nname: {vi: x, en: x}\nversion: 1.0.0\ncapabilities:\n  secrets: [" + strings.Join(secrets, ", ") + "]\n"
}

// COR-06 (N-11): plugin inv declaring WEBKIT_PLUGIN_INV_X_TOKEN while inv_x is registered is refused, in either
// registration order, with both ids in the message; plugins.strict_env_namespace=false only logs it.
func TestCOR06_SecretInLongerPluginNamespaceRefused(t *testing.T) {
	inv := &fakeMod{name: "inv", manifest: cor06Manifest("inv", "WEBKIT_PLUGIN_INV_TOKEN", "WEBKIT_PLUGIN_INV_X_TOKEN")}
	invX := &fakeMod{name: "inv_x", manifest: cor06Manifest("inv_x", "WEBKIT_PLUGIN_INV_X_TOKEN")}
	for name, order := range map[string][]module.Plugin{"short first": {inv, invX}, "long first": {invX, inv}} {
		t.Run(name, func(t *testing.T) {
			m := New(Config{}, slog.New(slog.DiscardHandler))
			_, err := m.Register(order[0])
			if err == nil {
				_, err = m.Register(order[1])
			}
			if err == nil || !strings.Contains(err.Error(), "plugin inv:") || !strings.Contains(err.Error(), "plugin inv_x") ||
				!strings.Contains(err.Error(), "WEBKIT_PLUGIN_INV_X_TOKEN") {
				t.Fatalf("want a refusal naming both plugins, got %v", err)
			}
		})
	}

	var logs bytes.Buffer
	m := New(Config{LenientEnvNamespace: true, DevAutoApprove: true}, slog.New(slog.NewTextHandler(&logs, nil)))
	for _, p := range []module.Plugin{inv, invX} {
		if _, err := m.Register(p); err != nil {
			t.Fatalf("lenient: %v", err)
		}
	}
	if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "WEBKIT_PLUGIN_INV_X_TOKEN") {
		t.Fatalf("lenient must log the conflict: %q", logs.String())
	}
	// SharedDeps (no isolation builder): the read is refused all the same.
	if _, err := (envSecrets{s: m.SpecFor("inv")}).Get("WEBKIT_PLUGIN_INV_X_TOKEN"); !errors.Is(err, module.ErrSecretNotDeclared) {
		t.Fatalf("shared deps read of inv_x's secret: %v", err)
	}
	t.Setenv("WEBKIT_PLUGIN_INV_TOKEN", "own")
	if v, err := (envSecrets{s: m.SpecFor("inv")}).Get("WEBKIT_PLUGIN_INV_TOKEN"); err != nil || v != "own" {
		t.Fatalf("own secret: %q %v", v, err)
	}
}

// Ids that are not nested keep working, and a nested pair without a crossing secret only logs a warning.
func TestCOR06_UnrelatedAndCleanNestedIDs(t *testing.T) {
	m := New(Config{}, slog.New(slog.DiscardHandler))
	for _, p := range []*fakeMod{
		{name: "inv", manifest: cor06Manifest("inv", "WEBKIT_PLUGIN_INV_TOKEN")},
		{name: "invx", manifest: cor06Manifest("invx", "WEBKIT_PLUGIN_INVX_TOKEN")},
		{name: "inv_y", manifest: cor06Manifest("inv_y", "WEBKIT_PLUGIN_INV_Y_TOKEN")},
	} {
		if _, err := m.Register(p); err != nil {
			t.Fatal(err)
		}
	}
}

// The shipped plugins (inventory, _evil, _dxfix, _e2edep) register together without a namespace conflict.
func TestCOR06_ShippedPluginsHaveNoEnvConflict(t *testing.T) {
	files, err := filepath.Glob("../../../plugins/*/plugin.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no plugins found: %v", err)
	}
	m := New(Config{}, slog.New(slog.DiscardHandler))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		man, err := module.ParseManifest(raw)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if _, err := m.Register(&fakeMod{name: man.ID, manifest: string(raw)}); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
}
