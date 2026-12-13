package storage

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
)

// BlobStore holds the bytes of an object version, keyed by its core.storage_objects id. It is the dataio.FileStore
// contract (export files use the same stores): PGBlobStore (default) or S3Store (storage.backend: s3).
type BlobStore = dataio.FileStore

// chunkSize bounds one stored chunk and the memory of a reader.
const chunkSize = 256 << 10

// PGBlobStore implements BlobStore on core.storage_chunks.
type PGBlobStore struct{ DB *pgxpool.Pool }

// Create implements BlobStore: writes are buffered into chunks of 256 KB.
func (p PGBlobStore) Create(ctx context.Context, id uuid.UUID) (io.WriteCloser, error) {
	if err := p.Delete(ctx, id); err != nil {
		return nil, err
	}
	w := &pgChunkWriter{ctx: ctx, db: p.DB, id: id}
	w.buf = bufio.NewWriterSize(chunkFlusher{w}, chunkSize)
	return w, nil
}

// Delete implements BlobStore.
func (p PGBlobStore) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := p.DB.Exec(ctx, `DELETE FROM core.storage_chunks WHERE object_id = $1`, id)
	return err
}

// Open implements BlobStore: ok=false when the object has no chunk (missing bytes; the service never opens an empty
// object), an error when the chunks are not the contiguous run 0..n-1 (a partial write). The reader also checks
// that each chunk follows the previous one.
func (p PGBlobStore) Open(ctx context.Context, id uuid.UUID) (io.ReadCloser, bool, error) {
	var n, last int
	if err := p.DB.QueryRow(ctx, `SELECT count(*), coalesce(max(seq), -1) FROM core.storage_chunks WHERE object_id = $1`, id).Scan(&n, &last); err != nil {
		return nil, false, err
	}
	if n == 0 {
		return nil, false, nil
	}
	if last != n-1 {
		return nil, false, fmt.Errorf("storage: object %s has %d chunks up to seq %d: %w", id, n, last, io.ErrUnexpectedEOF)
	}
	return &pgChunkReader{ctx: ctx, db: p.DB, id: id, seq: -1}, true, nil
}

type pgChunkWriter struct {
	ctx context.Context
	db  *pgxpool.Pool
	id  uuid.UUID
	seq int
	buf *bufio.Writer
}

type chunkFlusher struct{ w *pgChunkWriter }

func (f chunkFlusher) Write(b []byte) (int, error) {
	for off := 0; off < len(b); off += chunkSize {
		end := min(off+chunkSize, len(b))
		if _, err := f.w.db.Exec(f.w.ctx, `INSERT INTO core.storage_chunks (object_id, seq, data) VALUES ($1, $2, $3)`,
			f.w.id, f.w.seq, b[off:end]); err != nil {
			return off, err
		}
		f.w.seq++
	}
	return len(b), nil
}

func (w *pgChunkWriter) Write(b []byte) (int, error) { return w.buf.Write(b) }
func (w *pgChunkWriter) Close() error                { return w.buf.Flush() }

// Abort gives up a write: the buffered tail is dropped and nothing new is stored. Chunks already flushed stay until
// the caller deletes the object version (storage discard/reconcile), as before.
func (w *pgChunkWriter) Abort() error { return nil }

type pgChunkReader struct {
	ctx  context.Context
	db   *pgxpool.Pool
	id   uuid.UUID
	seq  int
	cur  []byte
	done bool
}

func (r *pgChunkReader) Read(p []byte) (int, error) {
	for len(r.cur) == 0 {
		if r.done {
			return 0, io.EOF
		}
		var seq int
		var data []byte
		err := r.db.QueryRow(r.ctx, `SELECT seq, data FROM core.storage_chunks WHERE object_id = $1 AND seq > $2 ORDER BY seq LIMIT 1`,
			r.id, r.seq).Scan(&seq, &data)
		if errors.Is(err, pgx.ErrNoRows) {
			r.done = true
			return 0, io.EOF
		}
		if err != nil {
			return 0, err
		}
		if seq != r.seq+1 {
			return 0, fmt.Errorf("storage: object %s: chunk %d after %d: %w", r.id, seq, r.seq, io.ErrUnexpectedEOF)
		}
		r.seq, r.cur = seq, data
	}
	n := copy(p, r.cur)
	r.cur = r.cur[n:]
	return n, nil
}

func (r *pgChunkReader) Close() error { return nil }
