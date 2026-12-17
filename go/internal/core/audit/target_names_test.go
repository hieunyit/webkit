package audit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// The audit list shows who or what an event touched: a core target (user, group...) carries its current name, a
// deleted one or a plugin type keeps its id (the UI then shows the type and a short id).
func TestAudit_TargetNames(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	user, group, gone, item := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1, $2, 'Lê Thu Hà', 'active'), ($3, $4, '', 'active')`,
		user, user.String()+"@example.test", gone, gone.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, 'Vận hành')`, group); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id = $1`, group)
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id = ANY($1)`, []uuid.UUID{user, gone})
	})

	mod := audit.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
		d.Clock = module.ClockFunc(time.Now)
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: user, IP: "127.0.0.1"})
	ids := map[string]uuid.UUID{}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		for _, e := range []module.AuditEntry{
			{Action: "user.updated", TargetType: "user", TargetID: user},
			{Action: "group.member_added", TargetType: "group", TargetID: group},
			{Action: "user.updated", TargetType: "user", TargetID: gone},
			{Action: "inv.item.update", TargetType: "item", TargetID: item},
		} {
			if err := mod.Service().InTx(actx, tx, e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The user without a name shows its email; then it is deleted: the event keeps only its id.
	if _, err := pool.Exec(ctx, `DELETE FROM core.users WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}

	get := func(url string) []byte {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, url, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: user}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	type target struct{ Type, ID, Name string }
	type event struct {
		ID     string
		Target target
	}
	var page struct{ Items []event }
	if err := json.Unmarshal(get("/api/v1/audit-events"), &page); err != nil {
		t.Fatal(err)
	}
	want := map[uuid.UUID]string{user: "Lê Thu Hà", group: "Vận hành", gone: gone.String(), item: item.String()}
	for _, e := range page.Items {
		id := uuid.MustParse(e.Target.ID)
		if e.Target.Name != want[id] {
			t.Errorf("%s target %s: name %q, want %q", e.Target.Type, id, e.Target.Name, want[id])
		}
		ids[e.Target.Type+e.Target.ID] = uuid.MustParse(e.ID)
	}
	if len(page.Items) != 4 {
		t.Fatalf("%d events, want 4", len(page.Items))
	}
	var one event
	_ = json.Unmarshal(get("/api/v1/audit-events/"+ids["group"+group.String()].String()), &one)
	if one.Target.Name != "Vận hành" {
		t.Fatalf("GET one: target name %q, want the group name", one.Target.Name)
	}
}
