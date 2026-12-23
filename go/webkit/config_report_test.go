package webkit

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
)

// CQ-10: serve without Redis reports the rest of the configuration in the same run; Run prints a configuration error
// once (stderr) and logs only that it stopped on one.
func TestCQ10_ServeReportsAllConfigProblemsOnce(t *testing.T) {
	t.Setenv("WEBKIT_REDIS_URL", "")
	t.Setenv("WEBKIT_APP_DEPLOY_ENV", "production")
	t.Setenv("WEBKIT_DB_URL", "postgres://u:hunter2pw@db/webkit?sslmode=disable")
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "")
	err := New(mustLoad(t, "../../webkit.yaml")).RunCommand(t.Context(), "serve", nil)
	var verr *config.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("want *config.ValidationError, got %T %v", err, err)
	}
	joined := strings.Join(verr.Problems, "\n")
	for _, k := range []string{"redis.url: required to serve", "keys.page_token:", "db.url: sslmode"} {
		if !strings.Contains(joined, k) {
			t.Errorf("missing %q in %q", k, verr.Problems)
		}
	}

	var stderr, logs bytes.Buffer
	reportStop(&stderr, slog.New(slog.NewJSONHandler(&logs, nil)), err)
	if n := strings.Count(stderr.String(), "redis.url"); n != 1 {
		t.Errorf("stderr mentions redis.url %d times: %q", n, stderr.String())
	}
	if strings.Contains(logs.String(), "redis.url") || !strings.Contains(logs.String(), `"kind":"config"`) {
		t.Errorf("log must only mark the config error: %q", logs.String())
	}
	if strings.Contains(stderr.String()+logs.String(), "hunter2pw") {
		t.Fatal("a secret leaks")
	}

	stderr.Reset()
	logs.Reset()
	reportStop(&stderr, slog.New(slog.NewJSONHandler(&logs, nil)), errors.New("listen tcp: address in use"))
	if !strings.Contains(stderr.String(), "address in use") || !strings.Contains(logs.String(), "address in use") {
		t.Errorf("other errors keep stderr and log: %q %q", stderr.String(), logs.String())
	}
}
