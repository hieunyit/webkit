package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

type countingHash struct {
	n int64
	h interface {
		Write([]byte) (int, error)
		Sum([]byte) []byte
	}
}

func (c *countingHash) Write(b []byte) (int, error) {
	c.n += int64(len(b))
	return c.h.Write(b)
}

// Put implements module.Storage.
func (n *nsStore) Put(ctx context.Context, key string, r io.Reader, opts module.PutOptions) (info module.ObjectInfo, err error) {
	defer func() { n.count("put", err) }()
	l, err := n.ready("put")
	if err != nil {
		return module.ObjectInfo{}, err
	}
	if !ValidKey(key) {
		return module.ObjectInfo{}, fmt.Errorf("%w: %q", module.ErrInvalidObjectKey, key)
	}
	maxSize := l.MaxObjectBytes
	if opts.MaxSize > 0 && opts.MaxSize < maxSize {
		maxSize = opts.MaxSize
	}
	ct := strings.TrimSpace(opts.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	id := uuid.New()
	fn := sanitizeFilename(opts.Filename)
	// Every byte in flight is reserved against the quota before it is written (review PSR3 #1), under the namespace row
	// lock, and in steps that follow what really arrives (external review #7): an upload of unknown size cannot hold
	// the whole quota while it trickles in. The reservation is given back at commit or discard.
	res := &reservingReader{ctx: ctx, n: n, id: id, r: r, max: maxSize, limits: l}
	if err := n.reservePending(ctx, id, key, ct, fn, res); err != nil {
		return module.ObjectInfo{}, err
	}
	ok := false
	defer func() {
		if !ok {
			n.s.discard(context.WithoutCancel(ctx), n.ns, id)
		}
	}()

	ch, err := n.writeBlob(ctx, id, key, res, opts.Scan)
	if err != nil {
		return module.ObjectInfo{}, err
	}
	sum := hex.EncodeToString(ch.h.Sum(nil))

	row, replaced, err := n.commitPending(ctx, id, key, l, ch.n, sum)
	if err != nil {
		return module.ObjectInfo{}, err
	}
	ok = true
	metrics.StorageBytesWritten.WithLabelValues(n.ns).Add(float64(ch.n))
	if replaced != uuid.Nil {
		n.s.discard(context.WithoutCancel(ctx), n.ns, replaced)
	}
	return row.info(), nil
}

// reservePending inserts the pending version id of key and takes its first quota reservation, in one transaction
// under the namespace lock. It records in res.granted what the upload may already hand out.
func (n *nsStore) reservePending(ctx context.Context, id uuid.UUID, key, ct, fn string, res *reservingReader) error {
	return pgx.BeginFunc(ctx, n.s.DB, func(tx pgx.Tx) error {
		u, err := lockNamespace(ctx, tx, n.ns)
		if err != nil {
			return err
		}
		var exists, pending, sealed bool
		var oldSize int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(size) FILTER (WHERE state = 'committed'), 0), count(*) FILTER (WHERE state = 'committed') > 0,
			count(*) FILTER (WHERE state = 'pending') > 0, count(*) FILTER (WHERE state = 'sealed') > 0 FROM core.storage_objects WHERE namespace = $1 AND key = $2`, n.ns, key).
			Scan(&oldSize, &exists, &pending, &sealed); err != nil {
			return err
		}
		if sealed {
			return module.ErrStorageKeySealed
		}
		resObj, credit := int64(1), int64(0)
		if exists { // a replacement adds no object
			resObj = 0
			// Only the growth over the version it replaces is reserved, because that one is freed at commit; counting
			// both would refuse other keys although the result fits. The credit goes to the first in-flight
			// replacement of a key only, so the blob store holds at most twice the quota (every object being replaced).
			if !pending {
				credit = min(oldSize, res.max)
				res.granted = credit
			}
		}
		step := min(reserveStep, res.max-res.granted, res.limits.QuotaBytes-u.bytes-u.reservedBytes)
		if (step <= 0 && res.granted == 0) || u.objects+u.reservedObjects+resObj > res.limits.MaxObjects {
			return module.ErrStorageQuota
		}
		step = max(step, 0)
		res.granted += step
		if _, err := tx.Exec(ctx, `INSERT INTO core.storage_objects (id, namespace, key, state, content_type, filename, reserved, reserved_objects, credit)
			VALUES ($1, $2, $3, 'pending', $4, $5, $6, $7, $8)`, id, n.ns, key, ct, fn, step, resObj, credit); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE core.storage_namespaces SET reserved_bytes = reserved_bytes + $2, reserved_objects = reserved_objects + $3
			WHERE namespace = $1`, n.ns, step, resObj)
		return err
	})
}

// writeBlob streams res into the blob of version id while hashing it (and scanning it when scanUpload is set), and
// publishes the blob only if nothing refuses the upload; otherwise the blob write is aborted.
func (n *nsStore) writeBlob(ctx context.Context, id uuid.UUID, key string, res *reservingReader, scanUpload bool) (*countingHash, error) {
	w, err := n.s.Blobs.Create(ctx, id)
	if err != nil {
		return nil, err
	}
	ch := &countingHash{h: sha256.New()}
	dst := io.MultiWriter(w, ch)
	var scanDone chan scanResult
	var pw *io.PipeWriter
	// Covers a panic of the caller's reader too: without it the scan goroutine would wait on the pipe forever and the
	// S3 spool file would stay in /tmp.
	closed := false
	defer func() {
		if closed {
			return
		}
		if pw != nil {
			_ = pw.CloseWithError(io.ErrUnexpectedEOF)
		}
		if aerr := abortBlob(w); aerr != nil {
			n.s.log().Warn("storage: abort of a refused upload failed, left for storage.reconcile", "id", id, "err", aerr)
		}
	}()
	if scanUpload && n.s.Scanner != nil {
		var pr *io.PipeReader
		pr, pw = io.Pipe()
		scanDone = make(chan scanResult, 1)
		go func() {
			sr := n.s.scan(ctx, pr)
			_, _ = io.Copy(io.Discard, pr) // never block the writer
			scanDone <- sr
		}()
		dst = io.MultiWriter(dst, pw)
	}
	_, cerr := io.Copy(dst, res)
	if pw != nil {
		_ = pw.CloseWithError(cerr)
	}
	var scan scanResult
	if scanDone != nil {
		scan = <-scanDone
	}
	// Decide before publishing the blob (review PSR3): on the S3 store w.Close() is the PUT, so a refused upload must
	// Abort instead (no object in the bucket, no temporary file left). The PG writer drops its buffered tail and the
	// deferred discard removes the chunks it already flushed.
	if refuse := n.refusal(key, cerr, scanDone != nil, scan); refuse != nil {
		return nil, refuse // aborted by the deferred function above
	}
	if scanDone != nil {
		metrics.StorageScans.WithLabelValues(n.ns, "clean").Inc()
	}
	closed = true
	if werr := w.Close(); werr != nil {
		return nil, werr
	}
	return ch, nil
}

// refusal returns why an upload that has been read must not be published, or nil: the read error, then an unavailable
// or positive antivirus scan.
func (n *nsStore) refusal(key string, cerr error, scanned bool, scan scanResult) error {
	switch {
	case cerr != nil:
		return cerr // ErrObjectTooLarge and ErrStorageQuota come from reservingReader
	case scanned && scan.err != nil:
		metrics.StorageScans.WithLabelValues(n.ns, "error").Inc()
		n.s.log().Error("storage: antivirus unavailable, upload refused (fail-closed)", "namespace", n.ns, "err", scan.err)
		return fmt.Errorf("%w: %w", module.ErrScanUnavailable, scan.err)
	case scanned && scan.infected:
		metrics.StorageScans.WithLabelValues(n.ns, "infected").Inc()
		n.s.log().Warn("storage: infected upload refused", "namespace", n.ns, "key", key, "signature", scan.sig)
		return fmt.Errorf("%w: %s", module.ErrInfected, scan.sig)
	}
	return nil
}

// commitPending makes the pending version id the committed one of key and retires the version it replaces, in one
// transaction under the namespace lock. replaced is the retired version (uuid.Nil if none), to discard after commit.
func (n *nsStore) commitPending(ctx context.Context, id uuid.UUID, key string, l Limits, size int64, sum string) (objRow, uuid.UUID, error) {
	var replaced uuid.UUID
	var row objRow
	err := pgx.BeginFunc(ctx, n.s.DB, func(tx pgx.Tx) error {
		u, err := lockNamespace(ctx, tx, n.ns)
		if err != nil {
			return err
		}
		bytes, count := u.bytes, u.objects
		// Our own reservation; no row = the reconciler already reclaimed this version (an upload slower than
		// storage.pending_ttl): fail rather than commit bytes that are being deleted.
		var resB, resO int64
		if err := tx.QueryRow(ctx, `SELECT reserved, reserved_objects FROM core.storage_objects WHERE id = $1 AND state = 'pending' FOR UPDATE`,
			id).Scan(&resB, &resO); err != nil {
			return fmt.Errorf("storage: commit %s: %w", id, err)
		}
		old, err := n.committed(ctx, tx, key, true)
		hasOld := err == nil
		if err != nil && !errors.Is(err, module.ErrNotFound) {
			return err
		}
		nb, no := bytes+size, count+1
		if hasOld {
			nb, no = nb-old.Size, no-1
		}
		if nb > l.QuotaBytes || no > l.MaxObjects {
			return module.ErrStorageQuota
		}
		if hasOld {
			replaced = old.ID
			if _, err := tx.Exec(ctx, `UPDATE core.storage_objects SET state = 'deleting', updated_at = now() WHERE id = $1`, old.ID); err != nil {
				return err
			}
		}
		row, err = scanObj(tx.QueryRow(ctx, `UPDATE core.storage_objects SET state = 'committed', size = $2, sha256 = $3, updated_at = now(),
			reserved = 0, reserved_objects = 0, credit = 0 WHERE id = $1 AND state = 'pending' RETURNING `+objCols, id, size, sum))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "storage_objects_published_or_sealed" {
			// Replacements retire the old version under the namespace lock. Only a seal can still own the slot.
			return module.ErrStorageKeySealed
		}
		if err != nil {
			return fmt.Errorf("storage: commit %s: %w", id, err)
		}
		if hasOld {
			if err := capCredit(ctx, tx, n.ns, key, size); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE core.storage_namespaces SET bytes = $2, objects = $3,
			reserved_bytes = greatest(reserved_bytes - $4, 0), reserved_objects = greatest(reserved_objects - $5, 0) WHERE namespace = $1`,
			n.ns, nb, no, resB, resO); err != nil {
			return err
		}
		setUsage(n.ns, nb, no, l)
		return nil
	})
	return row, replaced, err
}

type scanResult struct {
	infected bool
	sig      string
	err      error
}

// reserveStep is the first reservation of an upload; later steps follow its size, up to maxReserveStep.
const (
	reserveStep    = int64(256 << 10)
	maxReserveStep = int64(8 << 20)
)

// reservingReader passes an upload through and extends its quota reservation before handing out bytes beyond it, so
// what reaches the blob store is always reserved. More than max bytes is ErrObjectTooLarge; no quota left for the next
// byte is ErrStorageQuota.
type reservingReader struct {
	ctx     context.Context
	n       *nsStore
	id      uuid.UUID
	r       io.Reader
	limits  Limits
	max     int64
	granted int64 // bytes this upload may hand out (reservation plus the credit of the replaced version)
	read    int64
}

func (v *reservingReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	limit := min(v.granted, v.max)
	if v.read >= limit {
		// Only extend (or refuse) when there really is another byte.
		var one [1]byte
		if _, err := io.ReadFull(v.r, one[:]); err != nil {
			return 0, err
		}
		if v.read >= v.max {
			return 0, fmt.Errorf("%w: more than %d bytes", module.ErrObjectTooLarge, v.max)
		}
		if err := v.extend(); err != nil {
			return 0, err
		}
		p[0] = one[0]
		v.read++
		return 1, nil
	}
	if left := limit - v.read; int64(len(p)) > left {
		p = p[:left]
	}
	n, err := v.r.Read(p)
	v.read += int64(n)
	return n, err
}

// extend reserves the next step. It also touches the pending row, so an upload that keeps making progress is not
// reclaimed by storage.reconcile.
func (v *reservingReader) extend() error {
	return pgx.BeginFunc(v.ctx, v.n.s.DB, func(tx pgx.Tx) error {
		u, err := lockNamespace(v.ctx, tx, v.n.ns)
		if err != nil {
			return err
		}
		step := min(max(v.read, reserveStep), maxReserveStep, v.max-v.granted, v.limits.QuotaBytes-u.bytes-u.reservedBytes)
		if step <= 0 {
			return fmt.Errorf("%w: the upload outgrew the free quota", module.ErrStorageQuota)
		}
		tag, err := tx.Exec(v.ctx, `UPDATE core.storage_objects SET reserved = reserved + $2, updated_at = now() WHERE id = $1 AND state = 'pending'`, v.id, step)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("storage: upload %s was reclaimed (idle longer than storage.pending_ttl)", v.id)
		}
		if _, err := tx.Exec(v.ctx, `UPDATE core.storage_namespaces SET reserved_bytes = reserved_bytes + $2 WHERE namespace = $1`, v.n.ns, step); err != nil {
			return err
		}
		v.granted += step
		return nil
	})
}

// scan runs the scanner; a panic in it is an error (fail-closed) instead of the end of the process.
func (s *Service) scan(ctx context.Context, r io.Reader) (res scanResult) {
	defer func() {
		if v := recover(); v != nil {
			s.log().Error("storage: antivirus scanner panicked", "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			res = scanResult{err: fmt.Errorf("scanner panic: %v", v)}
		}
	}()
	inf, sig, err := s.Scanner.Scan(ctx, r)
	return scanResult{inf, sig, err}
}

// abortBlob gives up a blob write without publishing it. A store without Abort (not shipped here) is closed and
// left to the deferred discard, as before.
func abortBlob(w io.WriteCloser) error {
	if a, ok := w.(interface{ Abort() error }); ok {
		return a.Abort()
	}
	return w.Close()
}
