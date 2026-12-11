package dataio

import (
	"context"
	"errors"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/platform/db"
)

// FileStore keeps finished export files. The default implementation (PGFileStore) stores ordered chunks in
// core.exports_chunks; an object-storage implementation (S3, GCS...) can be plugged into Service.Files later
// without touching the export job or the download handler (S3).
type FileStore interface {
	// Create opens a streaming writer for the export id. Each Write call is stored as one chunk, so callers
	// should write bounded pieces (RunExport writes <= 256 KB).
	Create(ctx context.Context, id uuid.UUID) (io.WriteCloser, error)
	// Open streams the stored file in write order. ok=false when the store has no file for id.
	Open(ctx context.Context, id uuid.UUID) (rc io.ReadCloser, ok bool, err error)
	// Delete removes the stored file (failed or expired export).
	Delete(ctx context.Context, id uuid.UUID) error
}

// PGFileStore implements FileStore on core.exports_chunks (primary key export_id, seq).
type PGFileStore struct{ DB *pgxpool.Pool }

func (p PGFileStore) Create(ctx context.Context, id uuid.UUID) (io.WriteCloser, error) {
	// A re-run of the job must not append to a half-written previous attempt.
	if err := p.Delete(ctx, id); err != nil {
		return nil, err
	}
	return &pgChunkWriter{ctx: ctx, db: p.DB, id: id}, nil
}

func (p PGFileStore) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := p.DB.Exec(ctx, `DELETE FROM core.exports_chunks WHERE export_id = $1`, id)
	return err
}

func (p PGFileStore) Open(ctx context.Context, id uuid.UUID) (io.ReadCloser, bool, error) {
	r := &pgChunkReader{ctx: ctx, db: p.DB, id: id, seq: -1}
	if err := r.next(); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return r, true, nil
}

type pgChunkWriter struct {
	ctx context.Context
	db  *pgxpool.Pool
	id  uuid.UUID
	seq int
}

func (w *pgChunkWriter) Write(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	if _, err := w.db.Exec(w.ctx, `INSERT INTO core.exports_chunks (export_id, seq, data) VALUES ($1, $2, $3)`, w.id, w.seq, b); err != nil {
		return 0, err
	}
	w.seq++
	return len(b), nil
}

func (w *pgChunkWriter) Close() error { return nil }

// pgChunkReader fetches one chunk per query, ordered by seq, so memory is bounded by the chunk size.
type pgChunkReader struct {
	ctx context.Context
	db  *pgxpool.Pool
	id  uuid.UUID
	seq int
	cur []byte
}

func (r *pgChunkReader) next() error {
	var seq int
	var data []byte
	err := r.db.QueryRow(r.ctx, `SELECT seq, data FROM core.exports_chunks WHERE export_id = $1 AND seq > $2 ORDER BY seq LIMIT 1`, r.id, r.seq).Scan(&seq, &data)
	if db.IsNoRows(err) || errors.Is(err, pgx.ErrNoRows) {
		return io.EOF
	}
	if err != nil {
		return err
	}
	r.seq, r.cur = seq, data
	return nil
}

func (r *pgChunkReader) Read(p []byte) (int, error) {
	for len(r.cur) == 0 {
		if err := r.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.cur)
	r.cur = r.cur[n:]
	return n, nil
}

func (r *pgChunkReader) Close() error { return nil }
