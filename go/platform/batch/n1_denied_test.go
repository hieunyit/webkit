package batch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// denyScopeB allows every permission except on scope B.
type denyScopeB struct{ b uuid.UUID }

func (a denyScopeB) Check(_ context.Context, perm string, sc *module.ScopeRef) error {
	if sc != nil && sc.ID == a.b {
		return &module.PermissionError{Permission: perm}
	}
	return nil
}

func (denyScopeB) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

// outcomeSpy is an audit service: InTx entries (business, in the batch tx) and RecordOutcome entries (own tx).
type outcomeSpy struct {
	mu       sync.Mutex
	inTx     int
	outcomes []module.AuditEntry
}

func (s *outcomeSpy) InTx(context.Context, pgx.Tx, module.AuditEntry) error {
	s.mu.Lock()
	s.inTx++
	s.mu.Unlock()
	return nil
}

func (s *outcomeSpy) RecordOutcome(_ context.Context, result string, e module.AuditEntry) error {
	e.Result = result
	s.mu.Lock()
	s.outcomes = append(s.outcomes, e)
	s.mu.Unlock()
	return nil
}

// COMPLIANCE v5 gap #1 (AUD-02): objects of a batch refused for lack of right (permission_denied on their scope,
// self_action_forbidden from Apply) leave one authz.permission_denied entry each, with the batch_id, the object as
// target, its scope and {permission, route, code}, written after the batch tx (kept on all_or_nothing rollback).
// Objects failing for other reasons, and objects whose Apply already recorded its refusal, add nothing.
func TestN_1_BatchDeniedObjectsAudited(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	scA := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: uuid.New()}
	scB := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: uuid.New()}
	okID, outID, selfID, goneID, auditedID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()

	for _, mode := range []Mode{AllOrNothing, PerItem} {
		t.Run(string(mode), func(t *testing.T) {
			spy := &outcomeSpy{}
			spec := Spec[None]{
				Deps:       func() module.Deps { return module.Deps{DB: pool, Authz: denyScopeB{scB.ID}, Audit: spy} },
				Mode:       mode,
				Permission: "resource:archive",
				Scope: func(context.Context, pgx.Tx, []uuid.UUID) (map[uuid.UUID]*module.ScopeRef, error) {
					return map[uuid.UUID]*module.ScopeRef{okID: scA, outID: scB, selfID: scA, goneID: scA, auditedID: scA}, nil
				},
				Apply: func(ctx context.Context, _ pgx.Tx, id uuid.UUID, _ *None) (*module.Change, error) {
					switch id {
					case selfID:
						return nil, apierr.SelfActionForbidden()
					case goneID:
						return nil, apierr.NotFound()
					case auditedID: // Apply audits its own refusal: the batch must not add a second entry
						_ = spy.RecordOutcome(ctx, "denied", module.AuditEntry{Action: "authz.permission_denied", TargetID: id})
						apierr.MarkDeniedAudited(ctx)
						return nil, apierr.PermissionDenied("user:manage")
					}
					return &module.Change{Audit: module.AuditEntry{Action: "resource.archived", TargetID: id}}, nil
				},
			}
			rt := chi.NewRouter()
			rt.Post("/api/v1/resources:batchArchive", Handler(spec))
			ids := []uuid.UUID{okID, outID, selfID, goneID, auditedID}
			b, _ := json.Marshal(map[string]any{"ids": ids})
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/resources:batchArchive", strings.NewReader(string(b)))
			req.Header.Set("Content-Type", "application/json")
			rt.ServeHTTP(rec, req)
			want := map[Mode]int{AllOrNothing: 422, PerItem: 200}[mode]
			if rec.Code != want {
				t.Fatalf("status %d want %d: %s", rec.Code, want, rec.Body.String())
			}
			var batchID uuid.UUID
			if mode == PerItem {
				var resp Response
				_ = json.Unmarshal(rec.Body.Bytes(), &resp)
				batchID = resp.BatchID
				if resp.Failed != 4 || resp.Succeeded != 1 {
					t.Fatalf("per_item: %+v", resp)
				}
			}
			got := map[uuid.UUID]module.AuditEntry{}
			for _, e := range spy.outcomes[1:] { // [0] is the one Apply recorded itself
				got[e.TargetID] = e
			}
			if len(spy.outcomes) != 3 || len(got) != 2 {
				t.Fatalf("denied entries: %+v", spy.outcomes)
			}
			out, self := got[outID], got[selfID]
			if out.Action != "authz.permission_denied" || out.Result != "denied" || out.Scope != scB ||
				out.Changes["permission"] != "resource:archive" || out.Changes["code"] != apierr.CodePermissionDenied ||
				out.Changes["route"] != "POST /api/v1/resources:batchArchive" || out.TargetType != "resource" {
				t.Fatalf("out of scope entry: %+v", out)
			}
			if self.Changes["code"] != apierr.CodeSelfActionForbidden || self.Scope != scA {
				t.Fatalf("self entry: %+v", self)
			}
			if out.BatchID == uuid.Nil || out.BatchID != self.BatchID || (mode == PerItem && out.BatchID != batchID) {
				t.Fatalf("batch_id: %s %s (response %s)", out.BatchID, self.BatchID, batchID)
			}
		})
	}
}
