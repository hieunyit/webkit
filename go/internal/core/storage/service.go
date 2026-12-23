// Package storage is the core object store behind module.Deps.Storage (R3): per-namespace (module or plugin id)
// keys and quotas, metadata in core.storage_objects, bytes in a BlobStore (core.storage_chunks or an S3-compatible
// bucket), optional ClamAV scan, presigned same-origin downloads (GET /api/v1/files/{token}), a reconciler for
// interrupted writes and the orphan collectors of every module.
package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/upload"
)

// Limits are the effective quota of a namespace.
type Limits struct {
	QuotaBytes, MaxObjectBytes, MaxObjects int64
}

// LimitsFunc returns the namespace's limits on every call (a plugin's approval can change them at runtime); ok=false
// means the namespace has no storage (a plugin without capabilities.storage).
type LimitsFunc func() (Limits, bool)

// Service implements the object store. DB, Blobs and Audit are set by the component (Provide/Init).
type Service struct {
	DB      *pgxpool.Pool
	Blobs   BlobStore
	Audit   module.Audit
	Scanner Scanner // nil = scanning disabled (PutOptions.Scan is a no-op)
	Log     *slog.Logger
	Now     func() time.Time
	// DownloadKey signs presigned download tokens (HMAC-SHA256).
	DownloadKey []byte
	// Ceilings clamp every namespace (storage.max_quota_mb, storage.max_object_mb, storage.max_objects).
	Ceilings Limits
	// PendingTTL: a pending row older than this is an interrupted upload (storage.reconcile removes it). Default 1h.
	PendingTTL time.Duration
}

const (
	// FilesPath is the route of presigned downloads, relative to /api/v1.
	FilesPath    = "/files"
	defaultTTL   = 5 * time.Minute
	maxTTL       = time.Hour
	defaultLimit = 100
	maxLimit     = 1000
)

var keyRe = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)

// ValidKey reports whether key is a valid object key (module.Storage doc).
func ValidKey(key string) bool {
	if len(key) == 0 || len(key) > 512 || !keyRe.MatchString(key) {
		return false
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Clamp applies the core ceilings to a plugin's capability (0 max_objects = the ceiling).
func (s *Service) Clamp(c module.StorageCapability) Limits {
	l := Limits{QuotaBytes: c.QuotaMB << 20, MaxObjectBytes: c.MaxObjectMB << 20, MaxObjects: c.MaxObjects}
	if l.MaxObjects <= 0 {
		l.MaxObjects = s.Ceilings.MaxObjects
	}
	l.QuotaBytes = min(l.QuotaBytes, s.Ceilings.QuotaBytes)
	l.MaxObjectBytes = min(l.MaxObjectBytes, s.Ceilings.MaxObjectBytes, l.QuotaBytes)
	l.MaxObjects = min(l.MaxObjects, s.Ceilings.MaxObjects)
	return l
}

// For returns the module.Storage of namespace ns (a module or plugin id).
func (s *Service) For(ns string, limits LimitsFunc) module.Storage {
	return &nsStore{s: s, ns: ns, limits: limits}
}

type nsStore struct {
	s      *Service
	ns     string
	limits LimitsFunc
}

func (n *nsStore) ready(op string) (Limits, error) {
	if n.s.DB == nil || n.s.Blobs == nil {
		return Limits{}, module.ErrStorageUnavailable
	}
	l, ok := n.limits()
	if !ok {
		metrics.StorageOps.WithLabelValues(n.ns, op, "not_declared").Inc()
		return Limits{}, fmt.Errorf("storage %s: %w", n.ns, module.ErrStorageNotDeclared)
	}
	return l, nil
}

func (n *nsStore) count(op string, err error) {
	res := "ok"
	switch {
	case err == nil:
	case errors.Is(err, module.ErrNotFound):
		res = "not_found"
	case errors.Is(err, module.ErrStorageQuota):
		res = "quota"
	case errors.Is(err, module.ErrObjectTooLarge):
		res = "too_large"
	case errors.Is(err, module.ErrInfected):
		res = "infected"
	case errors.Is(err, module.ErrInvalidObjectKey):
		res = "invalid_key"
	default:
		res = "error"
	}
	metrics.StorageOps.WithLabelValues(n.ns, op, res).Inc()
}

type objRow struct {
	ID          uuid.UUID
	Namespace   string
	Key         string
	Size        int64
	ContentType string
	Filename    string
	SHA256      string
	CreatedAt   time.Time
}

func (r objRow) info() module.ObjectInfo {
	return module.ObjectInfo{Key: r.Key, Size: r.Size, ContentType: r.ContentType, Filename: r.Filename, SHA256: r.SHA256, CreatedAt: r.CreatedAt}
}

const objCols = `id, namespace, key, size, content_type, filename, sha256, created_at`

func scanObj(row pgx.Row) (objRow, error) {
	var r objRow
	err := row.Scan(&r.ID, &r.Namespace, &r.Key, &r.Size, &r.ContentType, &r.Filename, &r.SHA256, &r.CreatedAt)
	return r, err
}

func (n *nsStore) committed(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, key string, lock bool) (objRow, error) {
	sql := `SELECT ` + objCols + ` FROM core.storage_objects WHERE namespace = $1 AND key = $2 AND state = 'committed'`
	if lock {
		sql += ` FOR UPDATE`
	}
	r, err := scanObj(q.QueryRow(ctx, sql, n.ns, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return objRow{}, module.ErrNotFound
	}
	return r, err
}

// sanitizeFilename keeps a display name safe for Content-Disposition (upload.SanitizeFilename).
func sanitizeFilename(name string) string { return upload.SanitizeFilename(name) }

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
	err = pgx.BeginFunc(ctx, n.s.DB, func(tx pgx.Tx) error {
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
				credit = min(oldSize, maxSize)
				res.granted = credit
			}
		}
		step := min(reserveStep, maxSize-res.granted, l.QuotaBytes-u.bytes-u.reservedBytes)
		if (step <= 0 && res.granted == 0) || u.objects+u.reservedObjects+resObj > l.MaxObjects {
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
	if err != nil {
		return module.ObjectInfo{}, err
	}
	ok := false
	defer func() {
		if !ok {
			n.s.discard(context.WithoutCancel(ctx), n.ns, id)
		}
	}()

	w, err := n.s.Blobs.Create(ctx, id)
	if err != nil {
		return module.ObjectInfo{}, err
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
	if opts.Scan && n.s.Scanner != nil {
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
	var refuse error
	switch {
	case cerr != nil:
		refuse = cerr // ErrObjectTooLarge and ErrStorageQuota come from reservingReader
	case scanDone != nil && scan.err != nil:
		metrics.StorageScans.WithLabelValues(n.ns, "error").Inc()
		n.s.log().Error("storage: antivirus unavailable, upload refused (fail-closed)", "namespace", n.ns, "err", scan.err)
		refuse = fmt.Errorf("%w: %w", module.ErrScanUnavailable, scan.err)
	case scanDone != nil && scan.infected:
		metrics.StorageScans.WithLabelValues(n.ns, "infected").Inc()
		n.s.log().Warn("storage: infected upload refused", "namespace", n.ns, "key", key, "signature", scan.sig)
		refuse = fmt.Errorf("%w: %s", module.ErrInfected, scan.sig)
	}
	if refuse != nil {
		return module.ObjectInfo{}, refuse // aborted by the deferred function above
	}
	if scanDone != nil {
		metrics.StorageScans.WithLabelValues(n.ns, "clean").Inc()
	}
	closed = true
	if werr := w.Close(); werr != nil {
		return module.ObjectInfo{}, werr
	}
	sum := hex.EncodeToString(ch.h.Sum(nil))

	var replaced uuid.UUID
	var row objRow
	err = pgx.BeginFunc(ctx, n.s.DB, func(tx pgx.Tx) error {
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
		nb, no := bytes+ch.n, count+1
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
			reserved = 0, reserved_objects = 0, credit = 0 WHERE id = $1 AND state = 'pending' RETURNING `+objCols, id, ch.n, sum))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "storage_objects_published_or_sealed" {
			// Replacements retire the old version under the namespace lock. Only a seal can still own the slot.
			return module.ErrStorageKeySealed
		}
		if err != nil {
			return fmt.Errorf("storage: commit %s: %w", id, err)
		}
		if hasOld {
			if err := capCredit(ctx, tx, n.ns, key, ch.n); err != nil {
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

func setUsage(ns string, bytes, objects int64, l Limits) {
	metrics.StorageUsageBytes.WithLabelValues(ns).Set(float64(bytes))
	metrics.StorageUsageObjects.WithLabelValues(ns).Set(float64(objects))
	metrics.StorageQuotaBytes.WithLabelValues(ns).Set(float64(l.QuotaBytes))
}

// abortBlob gives up a blob write without publishing it. A store without Abort (not shipped here) is closed and
// left to the deferred discard, as before.
func abortBlob(w io.WriteCloser) error {
	if a, ok := w.(interface{ Abort() error }); ok {
		return a.Abort()
	}
	return w.Close()
}

// capCredit keeps in-flight replacements of key covered when the version they were to replace went away (review T-5):
// their credit stands for bytes freed at their commit, so whatever the key no longer holds becomes a reservation.
// size is the new committed size of the key, or -1 when it was deleted; then they also need an object slot again.
// Call it under the namespace lock. The sum of usage and reservations never grows by more than was just freed.
func capCredit(ctx context.Context, tx pgx.Tx, ns, key string, size int64) error {
	_, err := tx.Exec(ctx, `WITH old AS (SELECT id, greatest(credit - greatest($3::bigint, 0), 0) AS b,
				CASE WHEN $3::bigint < 0 AND reserved_objects = 0 THEN 1 ELSE 0 END AS o
			FROM core.storage_objects WHERE namespace = $1 AND key = $2 AND state = 'pending' FOR UPDATE),
		moved AS (UPDATE core.storage_objects s SET credit = s.credit - old.b, reserved = s.reserved + old.b,
				reserved_objects = s.reserved_objects + old.o
			FROM old WHERE s.id = old.id AND (old.b > 0 OR old.o > 0) RETURNING old.b, old.o)
		UPDATE core.storage_namespaces SET reserved_bytes = reserved_bytes + m.b, reserved_objects = reserved_objects + m.o
		FROM (SELECT coalesce(sum(b), 0)::bigint AS b, coalesce(sum(o), 0)::bigint AS o FROM moved) m WHERE namespace = $1`, ns, key, size)
	return err
}

// nsUsage is a core.storage_namespaces row: committed usage and the reservations of uploads in flight.
type nsUsage struct{ bytes, objects, reservedBytes, reservedObjects, sealed int64 }

// lockNamespace returns the usage counters of ns with its row locked (created on first use). Every transaction that
// changes objects of ns takes this lock first (lock order: namespace row, then object rows).
func lockNamespace(ctx context.Context, tx pgx.Tx, ns string) (u nsUsage, err error) {
	if _, err = tx.Exec(ctx, `INSERT INTO core.storage_namespaces (namespace) VALUES ($1) ON CONFLICT DO NOTHING`, ns); err != nil {
		return u, err
	}
	err = tx.QueryRow(ctx, `SELECT bytes, objects, reserved_bytes, reserved_objects, sealed FROM core.storage_namespaces WHERE namespace = $1 FOR UPDATE`,
		ns).Scan(&u.bytes, &u.objects, &u.reservedBytes, &u.reservedObjects, &u.sealed)
	return u, err
}

// releasePending moves a pending version to deleting with a conditional UPDATE and gives its reservation back, in
// one transaction. A version that is not pending (committed meanwhile, or already deleting) is left untouched.
// olderThan non-zero only releases a version idle since before it (the reconciler).
func (s *Service) releasePending(ctx context.Context, ns string, id uuid.UUID, olderThan time.Time) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := lockNamespace(ctx, tx, ns); err != nil {
			return err
		}
		var resB, resO int64
		err := tx.QueryRow(ctx, `WITH old AS (SELECT id, reserved, reserved_objects FROM core.storage_objects
				WHERE id = $1 AND state = 'pending' AND ($2::timestamptz IS NULL OR updated_at < $2) FOR UPDATE)
			UPDATE core.storage_objects o SET state = 'deleting', reserved = 0, reserved_objects = 0, credit = 0, updated_at = now()
			FROM old WHERE o.id = old.id RETURNING old.reserved, old.reserved_objects`, id, nullTime(olderThan)).Scan(&resB, &resO)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE core.storage_namespaces SET reserved_bytes = greatest(reserved_bytes - $2, 0),
			reserved_objects = greatest(reserved_objects - $3, 0) WHERE namespace = $1`, ns, resB, resO)
		return err
	})
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// purgeDeleting removes the bytes, then the row, of a version that is in state deleting. It never touches a pending
// or committed version (review PSR3 #2): the state is checked first, and deleting is terminal. Returns whether the
// row is gone.
func (s *Service) purgeDeleting(ctx context.Context, id uuid.UUID) (bool, error) {
	var state string
	err := s.DB.QueryRow(ctx, `SELECT state FROM core.storage_objects WHERE id = $1`, id).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		// The reconciler already removed this version. An upload slower than PendingTTL may have written bytes after
		// that: ids are never reused, so without a row no live object can own them.
		return true, s.Blobs.Delete(ctx, id)
	}
	if err != nil || state != "deleting" {
		return false, err
	}
	if err := s.Blobs.Delete(ctx, id); err != nil {
		return false, err
	}
	tag, err := s.DB.Exec(ctx, `DELETE FROM core.storage_objects WHERE id = $1 AND state = 'deleting'`, id)
	return err == nil && tag.RowsAffected() > 0, err
}

// discard drops a version that is not (or no longer) visible: a pending one is moved to deleting (its reservation
// given back), then the bytes and the row of a deleting version are removed. A committed version is never touched.
// A failure leaves the row for storage.reconcile.
func (s *Service) discard(ctx context.Context, ns string, id uuid.UUID) {
	if err := s.releasePending(ctx, ns, id, time.Time{}); err != nil {
		s.log().Warn("storage: release of a pending version failed, left for storage.reconcile", "id", id, "err", err)
		return
	}
	if _, err := s.purgeDeleting(ctx, id); err != nil {
		s.log().Warn("storage: purge failed, left for storage.reconcile", "id", id, "err", err)
	}
}

// Get implements module.Storage.
func (n *nsStore) Get(ctx context.Context, key string) (rc io.ReadCloser, info module.ObjectInfo, err error) {
	defer func() { n.count("get", err) }()
	if _, err = n.ready("get"); err != nil {
		return nil, module.ObjectInfo{}, err
	}
	row, err := n.committed(ctx, n.s.DB, key, false)
	if err != nil {
		return nil, module.ObjectInfo{}, err
	}
	rc, err = n.s.open(ctx, row)
	return rc, row.info(), err
}

func (s *Service) open(ctx context.Context, row objRow) (io.ReadCloser, error) {
	if row.Size == 0 { // an empty object has no blob (no chunk, or a store that skips empty writes)
		return io.NopCloser(strings.NewReader("")), nil
	}
	rc, ok, err := s.Blobs.Open(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("storage: bytes of %s/%s missing: %w", row.Namespace, row.Key, module.ErrNotFound)
	}
	return &countingReader{ReadCloser: rc, ns: row.Namespace, want: row.Size}, nil
}

// countingReader counts the bytes served and checks the total against the committed size: a truncated blob ends
// with io.ErrUnexpectedEOF instead of a short file that looks complete (review PSR3 #2).
type countingReader struct {
	io.ReadCloser
	ns   string
	want int64
	got  int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	c.got += int64(n)
	metrics.StorageBytesRead.WithLabelValues(c.ns).Add(float64(n))
	if c.got > c.want || (errors.Is(err, io.EOF) && c.got != c.want) {
		return n, fmt.Errorf("storage: blob has %d bytes, %d committed: %w", c.got, c.want, io.ErrUnexpectedEOF)
	}
	return n, err
}

// Stat implements module.Storage.
func (n *nsStore) Stat(ctx context.Context, key string) (info module.ObjectInfo, err error) {
	defer func() { n.count("stat", err) }()
	if _, err = n.ready("stat"); err != nil {
		return module.ObjectInfo{}, err
	}
	row, err := n.committed(ctx, n.s.DB, key, false)
	return row.info(), err
}

// Delete implements module.Storage: the row leaves the namespace and the audit entry is written in one transaction,
// the bytes are removed after the commit (or by storage.reconcile).
func (n *nsStore) Delete(ctx context.Context, key string) error {
	return n.remove(ctx, key, false)
}

func (n *nsStore) SealAndDelete(ctx context.Context, key string) error {
	return n.remove(ctx, key, true)
}

func (n *nsStore) remove(ctx context.Context, key string, seal bool) (err error) {
	op := "delete"
	if seal {
		op = "seal_and_delete"
	}
	defer func() { n.count(op, err) }()
	l, err := n.ready(op)
	if err != nil {
		return err
	}
	if !ValidKey(key) {
		return fmt.Errorf("%w: %q", module.ErrInvalidObjectKey, key)
	}
	var gone uuid.UUID
	err = pgx.BeginFunc(ctx, n.s.DB, func(tx pgx.Tx) error {
		u, err := lockNamespace(ctx, tx, n.ns)
		if err != nil {
			return err
		}
		old, err := n.committed(ctx, tx, key, true)
		if err != nil && !errors.Is(err, module.ErrNotFound) {
			return err
		}
		if err == nil {
			if _, err := tx.Exec(ctx, `UPDATE core.storage_objects SET state = 'deleting', updated_at = now() WHERE id = $1`, old.ID); err != nil {
				return err
			}
			nb, no := max(u.bytes-old.Size, 0), max(u.objects-1, 0)
			if _, err := tx.Exec(ctx, `UPDATE core.storage_namespaces SET bytes = $2, objects = $3 WHERE namespace = $1`, n.ns, nb, no); err != nil {
				return err
			}
			if err := capCredit(ctx, tx, n.ns, key, -1); err != nil {
				return err
			}
			if n.s.Audit != nil {
				if err := n.s.Audit.InTx(ctx, tx, module.AuditEntry{Action: AuditDelete, TargetType: "storage_object", TargetID: old.ID,
					Changes: map[string]any{"namespace": n.ns, "key": key, "size": old.Size}}); err != nil {
					return err
				}
			}
			setUsage(n.ns, nb, no, l)
			gone = old.ID
		}
		if seal {
			return n.seal(ctx, tx, u, l, key)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if gone != uuid.Nil {
		n.s.discard(context.WithoutCancel(ctx), n.ns, gone)
	}
	return nil
}

// seal inserts the permanent seal row of key (a repeated seal is a no-op). Seal rows never leave the namespace, so
// they are bounded on their own: at most l.MaxObjects per namespace (ErrStorageQuota beyond), counted in
// core.storage_namespaces.sealed under the namespace lock. A new seal is audited, also for a key that never existed.
func (n *nsStore) seal(ctx context.Context, tx pgx.Tx, u nsUsage, l Limits, key string) error {
	id := uuid.New()
	tag, err := tx.Exec(ctx, `INSERT INTO core.storage_objects (id, namespace, key, state)
		VALUES ($1, $2, $3, 'sealed') ON CONFLICT (namespace, key) WHERE state IN ('committed', 'sealed')
		DO NOTHING`, id, n.ns, key)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if u.sealed+1 > l.MaxObjects {
		return fmt.Errorf("%w: sealed keys limit %d reached", module.ErrStorageQuota, l.MaxObjects)
	}
	if _, err := tx.Exec(ctx, `UPDATE core.storage_namespaces SET sealed = sealed + 1 WHERE namespace = $1`, n.ns); err != nil {
		return err
	}
	if n.s.Audit != nil {
		return n.s.Audit.InTx(ctx, tx, module.AuditEntry{Action: AuditSeal, TargetType: "storage_object", TargetID: id,
			Changes: map[string]any{"namespace": n.ns, "key": key}})
	}
	return nil
}

// AuditDelete is the core audit action of Storage.Delete.
const AuditDelete = "storage.object.delete"

// AuditSeal is the core audit action of a new seal (SealAndDelete).
const AuditSeal = "storage.object.seal"

type listCursor struct {
	After  string `json:"a"`
	Prefix string `json:"p"`
}

// List implements module.Storage.
func (n *nsStore) List(ctx context.Context, prefix, pageToken string, limit int) (page module.ObjectPage, err error) {
	defer func() { n.count("list", err) }()
	if _, err = n.ready("list"); err != nil {
		return module.ObjectPage{}, err
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	after := ""
	if pageToken != "" {
		var c listCursor
		raw, derr := base64.RawURLEncoding.DecodeString(pageToken)
		if derr != nil || json.Unmarshal(raw, &c) != nil || c.Prefix != prefix {
			return module.ObjectPage{}, errors.New("storage: invalid page token")
		}
		after = c.After
	}
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
	rows, err := n.s.DB.Query(ctx, `SELECT `+objCols+` FROM core.storage_objects
		WHERE namespace = $1 AND state = 'committed' AND key LIKE $2 AND key COLLATE "C" > $3 ORDER BY key COLLATE "C" LIMIT $4`,
		n.ns, like, after, limit+1)
	if err != nil {
		return module.ObjectPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanObj(rows)
		if err != nil {
			return module.ObjectPage{}, err
		}
		page.Items = append(page.Items, r.info())
	}
	if err := rows.Err(); err != nil {
		return module.ObjectPage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		b, _ := json.Marshal(listCursor{After: page.Items[limit-1].Key, Prefix: prefix})
		page.NextPageToken = base64.RawURLEncoding.EncodeToString(b)
	}
	return page, nil
}

// Usage implements module.Storage.
func (n *nsStore) Usage(ctx context.Context) (module.StorageUsage, error) {
	l, err := n.ready("usage")
	if err != nil {
		return module.StorageUsage{}, err
	}
	u := module.StorageUsage{QuotaBytes: l.QuotaBytes, MaxObjectBytes: l.MaxObjectBytes, MaxCount: l.MaxObjects}
	err = n.s.DB.QueryRow(ctx, `SELECT bytes, objects FROM core.storage_namespaces WHERE namespace = $1`, n.ns).Scan(&u.Bytes, &u.Objects)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return u, err
}

// downloadToken is the signed payload of a presigned URL: the object version id, the expiry and the disposition.
type downloadToken struct {
	ID     uuid.UUID `json:"o"`
	Exp    int64     `json:"e"`
	Inline bool      `json:"i,omitempty"`
}

// PresignGet implements module.Storage.
func (n *nsStore) PresignGet(ctx context.Context, key string, opts module.PresignOptions) (u string, err error) {
	defer func() { n.count("presign", err) }()
	if _, err = n.ready("presign"); err != nil {
		return "", err
	}
	row, err := n.committed(ctx, n.s.DB, key, false)
	if err != nil {
		return "", err
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	ttl = min(ttl, maxTTL)
	return "/api/v1" + FilesPath + "/" + n.s.sign(downloadToken{ID: row.ID, Exp: n.s.now().Add(ttl).Unix(), Inline: opts.Inline}), nil
}

func (s *Service) mac(payload string) string {
	m := hmac.New(sha256.New, s.DownloadKey)
	m.Write([]byte("webkit-storage-download-v1:" + payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Service) sign(t downloadToken) string {
	b, _ := json.Marshal(t)
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + s.mac(p)
}

// verify returns the token payload when the signature matches and it has not expired.
func (s *Service) verify(tok string) (downloadToken, bool) {
	p, sig, ok := strings.Cut(tok, ".")
	if !ok || len(s.DownloadKey) == 0 || !hmac.Equal([]byte(sig), []byte(s.mac(p))) {
		return downloadToken{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(p)
	var t downloadToken
	if err != nil || json.Unmarshal(raw, &t) != nil || s.now().Unix() > t.Exp {
		return downloadToken{}, false
	}
	return t, true
}

// Reconcile finishes interrupted writes: a pending version idle for PendingTTL (an upload that crashed) is moved to
// deleting with a conditional UPDATE (its reservation given back) before anything touches its bytes, and deleting
// versions (replaced or deleted objects whose bytes were not removed) lose their bytes, then their row. A version
// that commits concurrently is never touched. It returns the number of rows removed (at most limit).
func (s *Service) Reconcile(ctx context.Context, limit int) (int, error) {
	if s.DB == nil || s.Blobs == nil {
		return 0, nil
	}
	ttl := s.PendingTTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	cutoff := s.now().Add(-ttl)
	rows, err := s.DB.Query(ctx, `SELECT id, namespace, state FROM core.storage_objects
		WHERE (state = 'pending' AND updated_at < $1) OR (state = 'deleting' AND updated_at < $2)
		ORDER BY updated_at LIMIT $3`, cutoff, s.now().Add(-time.Minute), limit)
	if err != nil {
		return 0, err
	}
	type cand struct {
		id        uuid.UUID
		ns, state string
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cand, error) {
		var c cand
		err := r.Scan(&c.id, &c.ns, &c.state)
		return c, err
	})
	if err != nil {
		return 0, err
	}
	done := 0
	for _, c := range cands {
		if c.state == "pending" {
			if err := s.releasePending(ctx, c.ns, c.id, cutoff); err != nil {
				metrics.StorageReconciled.WithLabelValues("error").Inc()
				s.log().Warn("storage.reconcile: release failed", "id", c.id, "err", err)
				continue
			}
		}
		gone, err := s.purgeDeleting(ctx, c.id)
		if err != nil {
			metrics.StorageReconciled.WithLabelValues("error").Inc()
			s.log().Warn("storage.reconcile: purge failed", "id", c.id, "err", err)
			continue
		}
		if gone {
			done++
			metrics.StorageReconciled.WithLabelValues("removed").Inc()
		}
	}
	return done, nil
}
