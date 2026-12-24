package webkit

import (
	"context"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/config"
)

// COR-01 review: anonymize-copy needs --confirm-database, and it must equal current_database() before anything is
// written.
func TestCOR01_AnonymizeCopyConfirmDatabase(t *testing.T) {
	staging := func() *App {
		app := New(&config.Config{})
		app.cfg.App.DeployEnv = "staging"
		return app
	}
	for _, args := range [][]string{nil, {"--confirm-database="}, {"--confirm-database", "  "}} {
		if err := staging().cliAnonymize(t.Context(), args); err == nil || !strings.Contains(err.Error(), "--confirm-database") {
			t.Errorf("%q: want a missing --confirm-database error, got %v", args, err)
		}
	}
	for _, args := range [][]string{{"--confirm-database=x", "extra"}, {"--nope"}} {
		if err := staging().cliAnonymize(t.Context(), args); err == nil || !strings.Contains(err.Error(), "usage: anonymize-copy") {
			t.Errorf("%q: want a usage error, got %v", args, err)
		}
	}

	pool := extPool(t) // migrated WEBKIT_TEST_DB
	uid := extUser(t, pool)
	t.Setenv("WEBKIT_DB_URL", testdb.URL(t))
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.App.DeployEnv = "staging"
	err = New(cfg).cliAnonymize(t.Context(), []string{"--confirm-database=not_this_db"})
	if err == nil || !strings.Contains(err.Error(), `--confirm-database="not_this_db"`) || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("want a database mismatch error, got %v", err)
	}
	var name string
	if err := pool.QueryRow(context.Background(), `SELECT name FROM core.users WHERE id=$1`, uid).Scan(&name); err != nil || name != "T" {
		t.Fatalf("user changed after a refused run: %q %v", name, err)
	}

	// Without the core privacy module (installCore not run, or a custom UseCore set) the module and plugin hooks
	// cannot be collected: refuse before anything is written.
	var db string
	if err := pool.QueryRow(context.Background(), `SELECT current_database()`).Scan(&db); err != nil {
		t.Fatal(err)
	}
	err = New(cfg).cliAnonymize(t.Context(), []string{"--confirm-database=" + db})
	if err == nil || !strings.Contains(err.Error(), "no core privacy module") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("want a refusal without the privacy module, got %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT name FROM core.users WHERE id=$1`, uid).Scan(&name); err != nil || name != "T" {
		t.Fatalf("user changed after a refused run: %q %v", name, err)
	}
}
