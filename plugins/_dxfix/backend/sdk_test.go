package backend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/module/moduletest"
)

// manifestCaps is the plugin's own declaration: the Kit approves exactly what plugin.yaml asks for, so a capability
// the code uses but the manifest forgot fails here and not in production.
func manifestCaps(t *testing.T) module.Capabilities {
	t.Helper()
	m, err := module.ParseManifest(New().Manifest())
	if err != nil {
		t.Fatal(err)
	}
	return m.Capabilities
}

func TestFindPeoplePagesWithLimitPlusOne(t *testing.T) {
	ctx := context.Background()
	k := moduletest.New(t)
	for _, n := range []string{"An", "Anh", "Ân", "Bình", "Bảo"} {
		k.Directory.AddUser(n)
	}
	got, pages, err := FindPeople(ctx, k.Deps(), "an", 2)
	if err != nil {
		t.Fatal(err)
	}
	// "an" folds diacritics: An, Anh, Ân match, Bình and Bảo do not. 3 rows with a page size of 2 = 2 pages.
	if len(got) != 3 || pages != 2 {
		t.Fatalf("got %v in %d pages", got, pages)
	}
	// exactly one full page: Next must be empty, never an empty second page (limit+1 read-ahead)
	got, pages, err = FindPeople(ctx, k.Deps(), "an", 3)
	if err != nil || len(got) != 3 || pages != 1 {
		t.Fatalf("exact page: %v %d %v", got, pages, err)
	}
	if _, _, err := FindPeople(ctx, k.Deps(), "", 2); !errors.Is(err, module.ErrInvalidArgument) {
		t.Fatalf("empty search text: %v", err)
	}
}

func TestFindPeoplePermissionDenied(t *testing.T) {
	ctx := context.Background()
	k := moduletest.New(t)
	k.Directory.AddUser("An")
	k.Capabilities.Revoke(module.CapUsersDirectory)
	_, _, err := FindPeople(ctx, k.Deps(), "an", 2)
	var pe *module.PermissionError
	if !errors.Is(err, module.ErrPermissionDenied) || !errors.As(err, &pe) || pe.Permission != module.CapUsersDirectory {
		t.Fatalf("got %v", err)
	}
	if NotifyAllowed(k.Deps()) {
		t.Fatal("notify was never granted")
	}
	k.Capabilities.Grant("notify")
	if !NotifyAllowed(k.Deps()) {
		t.Fatal("notify granted")
	}
}

// The manifest, not the Kit default, decides what the plugin may do.
func TestManifestCapabilitiesDriveTheKit(t *testing.T) {
	c := moduletest.CapabilitiesFromManifest(manifestCaps(t))
	for _, want := range []string{module.CapUsersDirectory, module.CapUsersPublic, "datasets_read:" + StatusDataset} {
		if !c.Has(want) {
			t.Errorf("plugin.yaml does not grant %s (profile internal@2: iam.directory, reporting.iam)", want)
		}
	}
	if c.Has(module.CapGroupsPublic) || c.Has("notify") {
		t.Error("the fixture asks for no groups and no notify")
	}
}

func TestUsersByStatusIsActorScoped(t *testing.T) {
	admin, other := uuid.New(), uuid.New()
	k := moduletest.New(t)
	k.Capabilities.Grant("datasets_read:" + StatusDataset)
	spec := module.DatasetSpec{
		ID: StatusDataset, Title: module.I18n{"en": "Users by status", "vi": "Người dùng theo trạng thái"}, Permissions: []string{"user:manage"},
		Metrics:    []module.DatasetMetric{{Name: "count", Label: module.I18n{"en": "Count", "vi": "Số lượng"}, Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions: []module.DatasetDimension{{Name: "status", Label: module.I18n{"en": "Status", "vi": "Trạng thái"}, Type: module.DatasetString}},
		Filters:    []module.DatasetFilter{},
	}
	// the registry fake has one global deny list; "who may see what" is the provider's job, exactly as in the core.
	err := k.Datasets.Add(spec, func(ctx context.Context, _ module.DatasetQuery) (*module.DatasetResult, error) {
		a, ok := module.ActorFrom(ctx)
		if !ok || a.ID != admin {
			return nil, &module.PermissionError{Permission: "user:manage"}
		}
		return &module.DatasetResult{Rows: [][]any{{"active", int64(7)}, {"disabled", int64(1)}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctxAs := func(id uuid.UUID) context.Context {
		return module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: id})
	}
	got, err := UsersByStatus(ctxAs(admin), k.Deps())
	if err != nil || got["active"] != 7 || got["disabled"] != 1 {
		t.Fatalf("admin: %v %v", got, err)
	}
	if _, err := UsersByStatus(ctxAs(other), k.Deps()); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("other user: %v", err)
	}
	// withdrawing the approval hides the dataset altogether (NotFound, not PermissionDenied: the plugin cannot probe)
	k.Capabilities.Revoke("datasets_read:" + StatusDataset)
	if _, err := UsersByStatus(ctxAs(admin), k.Deps()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("no datasets_read: %v", err)
	}
}

// The policy approval is an administrator's act in the core; the Kit models its outcome: approved (a client for the
// local server), declared but not approved (every request fails), not declared at all.
func TestFetchEchoNeedsPolicyApproval(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "echo:", r.URL.Path)
	}))
	t.Cleanup(srv.Close)

	k := moduletest.New(t)
	k.Config.Set("dx_echo_url", srv.URL)
	d := k.Deps()
	ctx := context.Background()

	if _, err := FetchEcho(ctx, d, "hello"); !errors.Is(err, module.ErrIntegrationNotDeclared) {
		t.Fatalf("undeclared id: %v", err)
	}
	k.Integrations.Declare(IntegrationID)
	if _, err := FetchEcho(ctx, d, "hello"); !errors.Is(err, module.ErrIntegrationUnavailable) {
		t.Fatalf("policy not approved: %v", err)
	}
	k.Integrations.Approve(IntegrationID, module.NewHTTPClient(srv.Client()))
	if got, err := FetchEcho(ctx, d, "hello"); err != nil || got != "echo:/hello" {
		t.Fatalf("approved: %q %v", got, err)
	}
	k.Integrations.Unapprove(IntegrationID)
	if _, err := FetchEcho(ctx, d, "hello"); !errors.Is(err, module.ErrIntegrationUnavailable) {
		t.Fatalf("approval withdrawn: %v", err)
	}
}

func TestExportCSVQuotaAndTTL(t *testing.T) {
	clock := moduletest.NewClock(time.Time{})
	w := moduletest.NewWorkspace(t, moduletest.WorkspaceOptions{Quota: 32, TTL: time.Hour, Now: clock.Now})
	d := module.Deps{Workspace: w}

	if err := ExportCSV(d, "out/people.csv", [][]string{{"name"}, {"An"}}); err != nil {
		t.Fatal(err)
	}
	r, err := w.Open("out/people.csv")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "name\nAn\n" {
		t.Fatalf("csv %q", b)
	}
	if err := ExportCSV(d, "../escape.csv", nil); !errors.Is(err, module.ErrWorkspacePath) {
		t.Fatalf("path: %v", err)
	}
	big := [][]string{{"0123456789012345678901234567890123456789"}}
	if err := ExportCSV(d, "big.csv", big); !errors.Is(err, module.ErrWorkspaceQuota) {
		t.Fatalf("quota: %v", err)
	}
	if _, err := w.Stat("big.csv"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("a failed export must leave no file: %v", err)
	}
	// TTL: nothing sleeps, the test moves the clock and the file's mtime
	clock.Advance(2 * time.Hour)
	old := clock.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(filepath.Join(w.Dir(), "out", "people.csv"), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Sweep(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Stat("out/people.csv"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("after TTL sweep: %v", err)
	}
	if names := slices.Collect(func(yield func(string) bool) {
		es, _ := w.List("")
		for _, e := range es {
			if !yield(e.Name) {
				return
			}
		}
	}); slices.Contains(names, "out/people.csv") {
		t.Fatalf("listed after sweep: %v", names)
	}
}
