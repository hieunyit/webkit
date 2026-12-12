package dataio_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/testkit"
)

// TestEXT_S3_ChunkedFileStore: export bytes are stored as ordered rows in exports_chunks (no file_data || chunk),
// streamed back in seq order, replaced on re-run, and removed with Delete.
func TestEXT_S3_ChunkedFileStore(t *testing.T) {
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	uid := testkit.NewUser(t, pool)
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.exports (id, kind, format, created_by, expires_at) VALUES ($1,'demo','csv',$2,$3)`, id, uid, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var fs dataio.FileStore = dataio.PGFileStore{DB: pool}
	w, err := fs.Create(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"alpha,", "beta,", "gamma\n"} {
		if _, err := w.Write([]byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	_ = w.Close()
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.exports_chunks WHERE export_id=$1`, id).Scan(&n)
	if n != 3 {
		t.Fatalf("chunks=%d", n)
	}
	var fileData []byte
	_ = pool.QueryRow(ctx, `SELECT file_data FROM core.exports WHERE id=$1`, id).Scan(&fileData)
	if fileData != nil {
		t.Fatal("file_data must stay unused")
	}
	rc, ok, err := fs.Open(ctx, id)
	if err != nil || !ok {
		t.Fatalf("open: ok=%v err=%v", ok, err)
	}
	b, _ := io.ReadAll(rc)
	if string(b) != "alpha,beta,gamma\n" {
		t.Fatalf("got %q", b)
	}
	// a re-run starts clean
	w, _ = fs.Create(ctx, id)
	_, _ = w.Write([]byte("x"))
	rc, _, _ = fs.Open(ctx, id)
	if b, _ = io.ReadAll(rc); string(b) != "x" {
		t.Fatalf("rerun got %q", b)
	}
	if err := fs.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := fs.Open(ctx, id); ok {
		t.Fatal("deleted file still opens")
	}
}

type recStore struct {
	dataio.PGFileStore
	deleted []uuid.UUID
}

func (r *recStore) Delete(ctx context.Context, id uuid.UUID) error {
	r.deleted = append(r.deleted, id)
	return r.PGFileStore.Delete(ctx, id)
}

// TestEXT2_R2_S7_RetentionDeletesFiles: expiring an export removes its file through FileStore.Delete.
func TestEXT2_R2_S7_RetentionDeletesFiles(t *testing.T) {
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	uid := testkit.NewUser(t, pool)
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.exports (id, kind, format, created_by, expires_at, status) VALUES ($1,'demo','csv',$2,$3,'succeeded')`, id, uid, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	rs := &recStore{PGFileStore: dataio.PGFileStore{DB: pool}}
	svc := &dataio.Service{DB: pool, Files: rs}
	if _, err := svc.RunRetention(ctx); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range rs.deleted {
		found = found || d == id
	}
	if !found {
		t.Fatal("FileStore.Delete not called for the expired export")
	}
}
