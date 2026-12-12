package jobs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// Gap #4 (A54, spec 5.1): :batchCancel/:batchRetry change existing jobs, so they take items [{id, version}] (the
// version GET /jobs now returns, the source of the job's ETag). :batchCancel compares it after the visibility check
// (creator or system:manage), so a stale version on someone else's job is still not_found.
func TestM_4_JobsBatchVersions(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	jmod := jobs.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(demoMod{
		jobs: []module.JobHandler{{Name: "demo.m4", Handle: func(context.Context, module.Job) error { return nil }}},
	}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{allow: map[string]bool{}} // no system:manage: only one's own jobs
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	svc := jmod.Service()
	me, other := uuid.New(), uuid.New()
	enqueue := func(owner uuid.UUID) uuid.UUID {
		id, err := svc.EnqueueID(module.WithActor(ctx, module.Actor{SubjectType: "user", ID: owner}), nil,
			module.EnqueueRequest{Name: "demo.m4", Key: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	j1, j2, foreign := enqueue(me), enqueue(me), enqueue(other)
	version := func(id uuid.UUID) int64 {
		var v int64
		if err := pool.QueryRow(ctx, `SELECT version FROM core.jobs WHERE id=$1`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	h := app.Handler()
	post := func(path string, body any) (*httptest.ResponseRecorder, map[string]any) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: me}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w, m
	}
	errsOf := func(m map[string]any) map[string]string {
		out := map[string]string{}
		list, _ := m["errors"].([]any)
		for _, e := range list {
			em, _ := e.(map[string]any)
			out[em["id"].(string)], _ = em["code"].(string)
		}
		return out
	}

	// The job payload (list items and GET) carries the version the items need, equal to its ETag.
	r := httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+j1.String(), nil)
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: me}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var got jobs.JobRecord
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 200 || got.Version != version(j1) || w.Header().Get("ETag") != fmt.Sprintf(`"v%d"`, got.Version) {
		t.Fatalf("job version: %d %s %s", w.Code, w.Header().Get("ETag"), w.Body.String())
	}

	if w, m := post("/api/v1/jobs:batchCancel", map[string]any{"ids": []uuid.UUID{j1}}); w.Code != http.StatusPreconditionRequired || m["code"] != "if_match_required" {
		t.Fatalf("ids: %d %s", w.Code, w.Body.String())
	}
	items := []map[string]any{{"id": j1, "version": version(j1)}, {"id": j2, "version": version(j2)}, {"id": foreign, "version": version(foreign)}}
	if _, err := pool.Exec(ctx, `UPDATE core.jobs SET progress = 5 WHERE id = ANY($1)`, []uuid.UUID{j2, foreign}); err != nil { // bumps version (trigger)
		t.Fatal(err)
	}
	w, m := post("/api/v1/jobs:batchCancel", map[string]any{"items": items})
	errs := errsOf(m)
	if w.Code != http.StatusUnprocessableEntity || len(errs) != 2 || errs[j2.String()] != "precondition_failed" || errs[foreign.String()] != "not_found" {
		t.Fatalf("stale + foreign: %d %s", w.Code, w.Body.String())
	}
	if rec, _ := svc.Get(ctx, j1); rec.Status != jobs.StatusQueued {
		t.Fatalf("all_or_nothing: j1 is %s", rec.Status)
	}
	w, _ = post("/api/v1/jobs:batchCancel", map[string]any{"items": []map[string]any{{"id": j1, "version": version(j1)}, {"id": j2, "version": version(j2)}}})
	if w.Code != 200 {
		t.Fatalf("fresh: %d %s", w.Code, w.Body.String())
	}
	if rec, _ := svc.Get(ctx, j2); rec.Status != jobs.StatusCancelled {
		t.Fatalf("j2 is %s", rec.Status)
	}
}
