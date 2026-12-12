package dataio_test

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/testkit"
)

// p6Store is a FileStore whose Delete fails for the ids in fail (object storage unreachable).
type p6Store struct {
	mu      sync.Mutex
	fail    map[uuid.UUID]bool
	deleted []uuid.UUID
}

func (s *p6Store) Create(context.Context, uuid.UUID) (io.WriteCloser, error) {
	return nil, errors.New("n/a")
}
func (s *p6Store) Open(context.Context, uuid.UUID) (io.ReadCloser, bool, error) {
	return nil, false, nil
}
func (s *p6Store) Delete(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail[id] {
		return errors.New("object storage unavailable")
	}
	s.deleted = append(s.deleted, id)
	return nil
}

// TestP_6_RetentionKeepsExportWhenFileDeleteFails: a failed FileStore.Delete is counted, the export is neither
// marked expired nor purged, and the next run retries it; the other expired exports are processed normally.
func TestP_6_RetentionKeepsExportWhenFileDeleteFails(t *testing.T) {
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	uid := testkit.NewUser(t, pool)
	ins := func(expires time.Time) uuid.UUID {
		id := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO core.exports (id, kind, format, created_by, expires_at, status) VALUES ($1,'demo','csv',$2,$3,'succeeded')`, id, uid, expires); err != nil {
			t.Fatal(err)
		}
		return id
	}
	status := func(id uuid.UUID) string {
		var st string
		if err := pool.QueryRow(ctx, `SELECT status FROM core.exports WHERE id=$1`, id).Scan(&st); err != nil {
			return "gone"
		}
		return st
	}
	stuck := ins(time.Now().Add(-time.Hour))
	old := ins(time.Now().Add(-2 * dataio.RetentionTTL)) // past the purge horizon too
	ok := ins(time.Now().Add(-time.Hour))
	fs := &p6Store{fail: map[uuid.UUID]bool{stuck: true, old: true}}
	svc := &dataio.Service{DB: pool, Files: fs}
	before := p6Count(t)

	if _, err := svc.RunRetention(ctx); err != nil {
		t.Fatal(err)
	}
	if got := p6Count(t) - before; got != 2 {
		t.Fatalf("failure metric +%v, want +2", got)
	}
	if status(stuck) != "succeeded" || status(old) != "succeeded" {
		t.Fatalf("export with an undeleted file must stay: stuck=%s old=%s", status(stuck), status(old))
	}
	if status(ok) != "expired" {
		t.Fatalf("other exports are still expired: %s", status(ok))
	}

	// next run: the store is reachable again
	fs.mu.Lock()
	fs.fail = nil
	fs.mu.Unlock()
	if _, err := svc.RunRetention(ctx); err != nil {
		t.Fatal(err)
	}
	if status(stuck) != "expired" || status(old) != "gone" {
		t.Fatalf("retry: stuck=%s old=%s", status(stuck), status(old))
	}
	retried := 0
	for _, id := range fs.deleted {
		if id == stuck || id == old {
			retried++
		}
	}
	if retried != 2 {
		t.Fatalf("files retried %d times, want 2", retried)
	}
}

func p6Count(t *testing.T) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.ExportFileDeleteFailures.Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}
