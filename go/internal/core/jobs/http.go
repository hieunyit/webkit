package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

type ListResult struct {
	Items         []JobRecord `json:"items"`
	NextPageToken string      `json:"next_page_token,omitempty"`
	TotalSize     *int64      `json:"total_size,omitempty"`
}

func (s *Service) cursorKey() []byte {
	return pagination.KeyFor("jobs")
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*JobRecord, error) {
	row, err := store.New(s.DB).GetJob(ctx, id)
	if err != nil {
		return nil, db.NotFound(err)
	}
	return newJobRecord(row), nil
}

// newJobRecord converts a generated row to the API representation.
func newJobRecord(r store.GetJobRow) *JobRecord {
	return &JobRecord{
		ID: r.ID, Kind: r.Name, Module: r.Module, Payload: r.Payload, Status: r.Status, Attempt: int(r.Attempt),
		MaxAttempts: int(r.MaxAttempts), RunAt: r.RunAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		Progress: int(r.Progress), ProgressMessage: r.ProgressMessage, Result: r.Result, Error: r.LastError,
		Cancellable: r.Cancellable, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func (m *Module) canAccessJob(ctx context.Context, j *JobRecord) bool {
	a, ok := module.ActorFrom(ctx)
	if !ok {
		return false
	}
	if j.CreatedBy != nil && *j.CreatedBy == a.ID {
		return true
	}
	return m.svc.Authz != nil && m.svc.Authz.Check(ctx, "system:manage", nil) == nil
}

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := q.Get("kind")
	status := q.Get("status")
	modName := q.Get("module")
	fh := sha256.Sum256([]byte(kind + "|" + status + "|" + modName))
	fhash := hex.EncodeToString(fh[:8])
	pageSize, after, includeTotal, err := pagination.KeysetParams(r, m.svc.cursorKey(), fhash, 2)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	statuses := []string{}
	if status != "" {
		statuses = strings.Split(status, ",")
	}
	dbq := store.New(m.svc.DB)

	var totalPtr *int64
	if includeTotal {
		tot, err := dbq.CountJobs(r.Context(), store.CountJobsParams{Kind: kind, Statuses: statuses, Module: modName})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		totalPtr = &tot
	}

	arg := store.ListJobsParams{Kind: kind, Statuses: statuses, Module: modName, MaxRows: int32(pageSize + 1)}
	if after != nil { // cursor values: created_at (RFC 3339) and id, both text
		if after[0] == nil || after[1] == nil {
			httpx.Fail(w, r, apierr.InvalidRequest("page_token không hợp lệ"))
			return
		}
		ts, err1 := time.Parse(time.RFC3339Nano, *after[0])
		cid, err2 := uuid.Parse(*after[1])
		if err1 != nil || err2 != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("page_token không hợp lệ"))
			return
		}
		arg.AfterCreatedAt, arg.AfterID = &ts, &cid
	}
	rows, err := dbq.ListJobs(r.Context(), arg)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := make([]JobRecord, 0, len(rows))
	for _, row := range rows {
		items = append(items, *newJobRecord(store.GetJobRow(row)))
	}
	var nextTok string
	if len(items) > pageSize {
		items = items[:pageSize]
		last := items[len(items)-1]
		ts, id := last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String()
		nextTok = pagination.EncodeKeyset(m.svc.cursorKey(), fhash, []*string{&ts, &id})
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, ListResult{Items: items, NextPageToken: nextTok, TotalSize: totalPtr})
}

func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := module.ActorFrom(r.Context()); !ok {
		httpx.Fail(w, r, apierr.Unauthenticated())
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "job_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.InvalidRequest("job_id không hợp lệ"))
		return
	}
	j, err := m.svc.Get(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !m.canAccessJob(r.Context(), j) {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	m.setJobETag(r, w, id)
	httpx.JSON(w, http.StatusOK, j)
}

func (m *Module) handleCancel(w http.ResponseWriter, r *http.Request) {
	if _, ok := module.ActorFrom(r.Context()); !ok {
		httpx.Fail(w, r, apierr.Unauthenticated())
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "job_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.InvalidRequest("job_id không hợp lệ"))
		return
	}
	j, err := m.svc.Get(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !m.canAccessJob(r.Context(), j) {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if err := m.checkJobIfMatch(r, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !j.Cancellable || (j.Status != StatusQueued && j.Status != StatusRunning) {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	now := m.svc.now()
	n, err := store.New(m.svc.DB).CancelJob(r.Context(), store.CancelJobParams{ID: id, Now: now})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n == 0 {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	j, err = m.svc.Get(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	m.setJobETag(r, w, id)
	httpx.JSON(w, http.StatusOK, j)
}

func (m *Module) handleRetry(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "job_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.InvalidRequest("job_id không hợp lệ"))
		return
	}
	j, err := m.svc.Get(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.checkJobIfMatch(r, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if j.Status != StatusFailed {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	now := m.svc.now()
	n, err := store.New(m.svc.DB).RetryJob(r.Context(), store.RetryJobParams{ID: id, Now: now})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n == 0 {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	j, err = m.svc.Get(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	m.setJobETag(r, w, id)
	httpx.JSON(w, http.StatusOK, j)
}

// jobVersion reads the row version used as the job's ETag.
func (m *Module) jobVersion(ctx context.Context, id uuid.UUID) (int64, error) {
	return store.New(m.svc.DB).GetJobVersion(ctx, id)
}

func (m *Module) checkJobIfMatch(r *http.Request, id uuid.UUID) error {
	v, err := m.jobVersion(r.Context(), id)
	if err != nil {
		return err
	}
	return etag.CheckIfMatch(r, v)
}

func (m *Module) setJobETag(r *http.Request, w http.ResponseWriter, id uuid.UUID) {
	if v, err := m.jobVersion(r.Context(), id); err == nil {
		etag.Set(w, v)
	}
}
