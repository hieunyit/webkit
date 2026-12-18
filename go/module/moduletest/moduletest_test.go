package moduletest_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/module/moduletest"
)

// syncer is a plugin-shaped unit under test: it refuses to treat an empty directory as "everyone was deleted".
type syncer struct{ d module.Deps }

func (s syncer) Run(ctx context.Context) (int, error) {
	if err := s.d.Capabilities.Require(module.CapUsersDirectory); err != nil {
		return 0, err
	}
	pg, err := s.d.Directory.Users.Page(ctx, module.PageRequest{})
	return len(pg.Items), err
}

func TestA6_KitWiresApprovalSetIntoDirectory(t *testing.T) {
	k := moduletest.New(t)
	k.Directory.AddUser("An")
	k.Directory.AddUser("Bình")
	s := syncer{k.Deps()}
	if n, err := s.Run(context.Background()); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	k.Capabilities.Revoke(module.CapUsersDirectory)
	if _, err := s.Run(context.Background()); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("revoked: %v", err)
	}
	// the directory itself follows the approval set, not only Require
	if _, err := k.Deps().Directory.Users.Page(context.Background(), module.PageRequest{}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("directory with a revoked view: %v", err)
	}
	k.Capabilities.Grant(module.CapUsersDirectory)
	if n, err := s.Run(context.Background()); err != nil || n != 2 {
		t.Fatalf("re-granted: n=%d err=%v", n, err)
	}
}

func TestA6_CapabilitiesFromManifest(t *testing.T) {
	c := moduletest.CapabilitiesFromManifest(module.Capabilities{CoreRead: []string{"users_public"}, Notify: true})
	if !c.Has("core_read:users_public") || !c.Has("notify") || c.Has("core_read:groups_public") {
		t.Fatal("manifest capabilities")
	}
	c.Revoke("notify")
	c.Grant("core_read:groups_public")
	if c.Has("notify") || !c.Set().Has("core_read:groups_public") {
		t.Fatal("grant / revoke")
	}
	if err := c.Set().Require("notify"); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("%v", err)
	}
}

func TestA6_DatasetsFollowDatasetsRead(t *testing.T) {
	ctx := context.Background()
	k := moduletest.New(t)
	spec := module.DatasetSpec{ID: "inv.stock", Title: module.I18n{"en": "Stock", "vi": "Kho"}, Permissions: []string{"inv.read"},
		Metrics:    []module.DatasetMetric{{Name: "items", Label: module.I18n{"en": "Items", "vi": "Mục"}, Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions: []module.DatasetDimension{}, Filters: []module.DatasetFilter{}}
	if err := k.Datasets.Add(spec, func(_ context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
		return &module.DatasetResult{Rows: [][]any{{int64(3)}}}, nil
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	deps := k.Deps()
	if cat, _ := deps.Datasets.Catalog(ctx); len(cat) != 0 {
		t.Fatalf("a dataset outside datasets_read must be hidden: %+v", cat)
	}
	if _, err := deps.Datasets.Query(ctx, "inv.stock", module.DatasetQuery{}); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("hidden dataset: %v", err)
	}
	k.Capabilities.Grant("datasets_read:inv.stock")
	res, err := deps.Datasets.Query(ctx, "inv.stock", module.DatasetQuery{Metrics: []string{"items"}})
	if err != nil || len(res.Rows) != 1 {
		t.Fatalf("query: %+v %v", res, err)
	}
	var qe *module.DatasetQueryError
	if _, err := deps.Datasets.Query(ctx, "inv.stock", module.DatasetQuery{Metrics: []string{"nope"}}); !errors.As(err, &qe) {
		t.Fatalf("bad metric: %v", err)
	}
	k.Datasets.Deny("inv.read")
	var pe *module.PermissionError
	if _, err := deps.Datasets.Query(ctx, "inv.stock", module.DatasetQuery{Metrics: []string{"items"}}); !errors.As(err, &pe) {
		t.Fatalf("denied permission: %v", err)
	}
	if got := k.Datasets.Queried(); len(got) < 2 || got[0] != "inv.stock" {
		t.Fatalf("queried %v", got)
	}
}

func TestA6_WorkspaceQuotaTTLWithClock(t *testing.T) {
	clock := moduletest.NewClock(time.Time{})
	w := moduletest.NewWorkspace(t, moduletest.WorkspaceOptions{Quota: 8, TTL: time.Hour, Now: clock.Now})
	f, err := w.Create("a.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(f, "123456789"); !errors.Is(err, module.ErrWorkspaceQuota) {
		t.Fatalf("quota: %v", err)
	}
	_, _ = io.WriteString(f, "1234")
	_ = f.Close()
	if _, err := w.Create("../x"); !errors.Is(err, module.ErrWorkspacePath) {
		t.Fatalf("path: %v", err)
	}
	clock.Advance(2 * time.Hour)
	old := clock.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(filepath.Join(w.Dir(), "a.csv"), old, old); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Sweep(); err != nil || n != 1 {
		t.Fatalf("sweep n=%d err=%v", n, err)
	}
	if _, err := w.Stat("a.csv"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("after sweep: %v", err)
	}
}

func TestA6_KitGoRunsAndStopsWithTest(t *testing.T) {
	var started, stopped bool
	t.Run("sub", func(t *testing.T) {
		k := moduletest.New(t)
		started = false
		k.Deps().Go("w", func(ctx context.Context) { started = true; <-ctx.Done(); stopped = true })
	})
	if !stopped && started {
		t.Fatal("Go goroutine outlived the test")
	}
}

func TestA6_IntegrationsDeclaredApprovedUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	t.Cleanup(srv.Close)
	in := moduletest.New(t).Deps().Integrations
	if _, err := in.Client("erp"); !errors.Is(err, module.ErrIntegrationNotDeclared) {
		t.Fatalf("undeclared: %v", err)
	}
	k := moduletest.New(t)
	k.Integrations.Declare("erp")
	c, err := k.Deps().Integrations.Client("erp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(srv.URL); !errors.Is(err, module.ErrIntegrationUnavailable) {
		t.Fatalf("declared, not approved: %v", err)
	}
	k.Integrations.Approve("erp", nil)
	c, _ = k.Deps().Integrations.Client("erp")
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

func TestA6_ConfigMap(t *testing.T) {
	k := moduletest.New(t)
	k.Config.Set("url", "http://x")
	k.Config.Set("n", 3)
	k.Config.Set("on", true)
	c := k.Deps().Config
	if c.String("url", "d") != "http://x" || c.String("missing", "d") != "d" || c.Int("n", 0) != 3 || !c.Bool("on", false) || c.Int("url", 9) != 9 {
		t.Fatal("typed getters")
	}
	var into struct {
		URL string `json:"url"`
		N   int    `json:"n"`
		On  bool   `json:"on"`
	}
	if err := c.Decode(&into); err != nil || into.URL != "http://x" || into.N != 3 || !into.On {
		t.Fatalf("decode: %+v %v", into, err)
	}
	var strict struct {
		URL string `json:"url"`
	}
	if err := c.Decode(&strict); err == nil {
		t.Fatal("an unknown field must fail the strict decode")
	}
}
