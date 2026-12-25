package webkit

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/platform/config"
)

// TestEXT2_R2_S7_SPATraversal: paths with ../ never leave the web dir, and the file server sees the cleaned path.
func TestEXT2_R2_S7_SPATraversal(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "web")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("INDEX"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "secret.txt"), []byte("TOPSECRET"), 0o644)
	h := spaChain(dir, middleware.SecurityHeadersOptions{})
	for _, p := range []string{"/../secret.txt", "/assets/../../secret.txt", "/%2e%2e/secret.txt", "/..%2fsecret.txt", "/a/../../secret.txt"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path = p
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), "TOPSECRET") {
			t.Fatalf("%s leaked a file outside the web dir", p)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/x/../index.html", nil))
	if w.Code != http.StatusOK && w.Code != http.StatusMovedPermanently {
		t.Fatalf("clean path: %d", w.Code)
	}
}

// TestEXT2_R2_5_JobsConcurrencyRootKey: jobs.concurrency (root key) reaches the worker pool.
func TestEXT2_R2_5_JobsConcurrencyRootKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	_ = os.WriteFile(p, []byte("jobs:\n  concurrency: 7\n"), 0o600)
	cfg := mustLoad(t, p)
	jm := jobs.New()
	app := New(cfg).UseCore(jm)
	if err := app.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := jm.Service().Concurrency; got != 7 {
		t.Fatalf("Concurrency=%d want 7", got)
	}
}

// jobs.lease_duration (root key) reaches the jobs service, which uses it for handlers without their own Lease.
func TestJobsLeaseDurationRootKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	_ = os.WriteFile(p, []byte("jobs:\n  lease_duration: 90s\n"), 0o600)
	cfg := mustLoad(t, p)
	jm := jobs.New()
	app := New(cfg).UseCore(jm)
	if err := app.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := jm.Service().LeaseDuration; got != 90*time.Second {
		t.Fatalf("LeaseDuration=%v want 90s", got)
	}
}

// TestEXT2_R2_7_UsersExportKind: core.users export kind exists with the list permission and spec columns.
func TestEXT2_R2_7_UsersExportKind(t *testing.T) {
	ks := coreExports{}.Extensions().ExportKinds
	if len(ks) != 1 || ks[0].Code() != "core.users" || ks[0].Permission() != "user:manage" || len(ks[0].Columns()) < 5 {
		t.Fatalf("kinds=%v", ks)
	}
}

func mustLoad(t *testing.T, p string) *config.Config {
	t.Helper()
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
