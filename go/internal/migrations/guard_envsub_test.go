package migrations

import (
	"strings"
	"testing"
	"testing/fstest"
)

// TestT_PluginGuardGooseEnvsub: a plugin migration cannot switch on goose's environment substitution, in any spelling
// goose accepts, while the annotations plugins need keep working.
func TestT_PluginGuardGooseEnvsub(t *testing.T) {
	check := func(sql string) error {
		return CheckPluginSchema("inv", fstest.MapFS{"1.sql": {Data: []byte(sql)}})
	}
	const table = "CREATE TABLE inv.t (v text DEFAULT '${WEBKIT_DB_URL}');\n"
	for _, a := range []string{
		"-- +goose ENVSUB ON", "-- +goose envsub on", "--+goose ENVSUB ON", "-- +goose ENVSUB ON\r", "-- +goose ENV--SUB ON",
		"-- ENVSUB +goose ON", "-- +goose ENV\u017fUB ON", "-- +goose ENVSUB OFF",
	} {
		for _, sql := range []string{a + "\n-- +goose Up\n" + table, "-- +goose Up\n" + a + "\n" + table,
			"-- +goose Up\nCREATE TABLE inv.a (id int);\n-- +goose Down\n" + a + "\n" + table} {
			if err := check(sql); err == nil || !strings.Contains(err.Error(), "goose annotation") {
				t.Errorf("%q: err=%v", sql, err)
			}
		}
	}
	for _, sql := range []string{
		"-- +goose Up\n" + table + "-- +goose Down\nDROP TABLE inv.t;\n",
		"-- +goose NO TRANSACTION\n-- +goose up\r\n-- +goose StatementBegin\n" + table + "-- +goose StatementEnd\n",
		"-- +goose Up\n-- envsub is only a word here\n" + table,
	} {
		if err := check(sql); err != nil {
			t.Errorf("%q: %v", sql, err)
		}
	}
}
