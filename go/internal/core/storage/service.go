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
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	// Fast refusal before streaming: the namespace is already at its quota (the authoritative check is at commit).
	var used, objects int64
	_ = n.s.DB.QueryRow(ctx, `SELECT bytes, objects FROM core.storage_namespaces WHERE namespace = $1`, n.ns).Scan(&used, &objects)
	if used >= l.QuotaBytes {
		return module.ObjectInfo{}, module.ErrStorageQuota
	}
	ct := strings.TrimSpace(opts.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	id := uuid.New()
	fn := sanitizeFilename(opts.Filename)
	if _, err := n.s.DB.Exec(ctx, `INSERT INTO core.storage_objects (id, namespace, key, state, content_type, filename)
		VALUES ($1, $2, $3, 'pending', $4, $5)`, id, n.ns, key, ct, fn); err != nil {
		return module.ObjectInfo{}, err
	}
	ok := false
	defer func() {
		if !ok {
			n.s.discard(context.WithoutCancel(ctx), id)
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
	if opts.Scan && n.s.Scanner != nil {
		var pr *io.PipeReader
		pr, pw = io.Pipe()
		scanDone = make(chan scanResult, 1)
		go func() {
			inf, sig, serr := n.s.Scanner.Scan(ctx, pr)
			_, _ = io.Copy(io.Discard, pr) // never block the writer
			scanDone <- scanResult{inf, sig, serr}
		}()
		dst = io.MultiWriter(dst, pw)
	}
	_, cerr := io.Copy(dst, io.LimitReader(r, maxSize+1))
	if pw != nil {
		_ = pw.CloseWithError(cerr)
	}
	werr := w.Close()
	var scan scanResult
	if scanDone != nil {
		scan = <-scanDone
	}
	switch {
	case cerr != nil:
		return module.ObjectInfo{}, cerr
	case ch.n > maxSize:
		return module.ObjectInfo{}, fmt.Errorf("%w: more than %d bytes", module.ErrObjectTooLarge, maxSize)
	case werr != nil:
		return module.ObjectInfo{}, werr
	}
	if scanDone != nil {
		switch {
		case scan.err != nil:
			metrics.StorageScans.WithLabelValues(n.ns, "error").Inc()
			n.s.log().Error("storage: antivirus unavailable, upload refused (fail-closed)", "namespace", n.ns, "err", scan.err)
			return module.ObjectInfo{}, fmt.Errorf("%w: %w", module.ErrScanUnavailable, scan.err)
		case scan.infected:
			metrics.StorageScans.WithLabelValues(n.ns, "infected").Inc()
			n.s.log().Warn("storage: infected upload refused", "namespace", n.ns, "key", key, "signature", scan.sig)
			return module.ObjectInfo{}, fmt.Errorf("%w: %s", module.ErrInfected, scan.sig)
		}
		metrics.StorageScans.WithLabelValues(n.ns, "clean").Inc()
	}
	sum := hex.EncodeToString(ch.h.Sum(nil))

	var replaced uuid.UUID
	var row objRow
	err = pgx.BeginFunc(ctx, n.s.DB, func(tx pgx.Tx) error {
		bytes, count, err := lockNamespace(ctx, tx, n.ns)
		if err != nil {
			return err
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
		row, err = scanObj(tx.QueryRow(ctx, `UPDATE core.storage_objects SET state = 'committed', size = $2, sha256 = $3, updated_at = now()
			WHERE id = $1 AND state = 'pending' RETURNING `+objCols, id, ch.n, sum))
		if err != nil {
			return fmt.Errorf("storage: commit %s: %w", id, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE core.storage_namespaces SET bytes = $2, objects = $3 WHERE namespace = $1`, n.ns, nb, no); err != nil {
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
		n.s.discard(context.WithoutCancel(ctx), replaced)
	}
	return row.info(), nil
}

type scanResult struct {
	infected bool
	sig      string
	err      error
}

func setUsage(ns string, bytes, objects int64, l Limits) {
	metrics.StorageUsageBytes.WithLabelValues(ns).Set(float64(bytes))
	metrics.StorageUsageObjects.WithLabelValues(ns).Set(float64(objects))
	metrics.StorageQuotaBytes.WithLabelValues(ns).Set(float64(l.QuotaBytes))
}

// lockNamespace returns the usage counters of ns with its row locked (created on first use).
func lockNamespace(ctx context.Context, tx pgx.Tx, ns string) (bytes, objects int64, err error) {
	if _, err = tx.Exec(ctx, `INSERT INTO core.storage_namespaces (namespace) VALUES ($1) ON CONFLICT DO NOTHING`, ns); err != nil {
		return 0, 0, err
	}
	err = tx.QueryRow(ctx, `SELECT bytes, objects FROM core.storage_namespaces WHERE namespace = $1 FOR UPDATE`, ns).Scan(&bytes, &objects)
	return bytes, objects, err
}

// discard removes the bytes then the row of an object version that is not (or no longer) visible. A failure leaves
// the row in state deleting for storage.reconcile.
func (s *Service) discard(ctx context.Context, id uuid.UUID) {
	if _, err := s.DB.Exec(ctx, `UPDATE core.storage_objects SET state = 'deleting', updated_at = now() WHERE id = $1 AND state <> 'committed'`, id); err != nil {
		s.log().Warn("storage: mark deleting failed", "id", id, "err", err)
		return
	}
	if err := s.Blobs.Delete(ctx, id); err != nil {
		s.log().Warn("storage: blob delete failed, left for storage.reconcile", "id", id, "err", err)
		return
	}
	if _, err := s.DB.Exec(ctx, `DELETE FROM core.storage_objects WHERE id = $1 AND state = 'deleting'`, id); err != nil {
		s.log().Warn("storage: row delete failed, left for storage.reconcile", "id", id, "err", err)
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
	rc, ok, err := s.Blobs.Open(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("storage: bytes of %s/%s missing: %w", row.Namespace, row.Key, module.ErrNotFound)
	}
	return &countingReader{ReadCloser: rc, ns: row.Namespace}, nil
}

type countingReader struct {
	io.ReadCloser
	ns string
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	metrics.StorageBytesRead.WithLabelValues(c.ns).Add(float64(n))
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
func (n *nsStore) Delete(ctx context.Context, key string) (err error) {
	defer func() { n.count("delete", err) }()
	l, err := n.ready("delete")
	if err != nil {
		return err
	}
	if !ValidKey(key) {
		return fmt.Errorf("%w: %q", module.ErrInvalidObjectKey, key)
	}
	var gone uuid.UUID
	err = pgx.BeginFunc(ctx, n.s.DB, func(tx pgx.Tx) error {
		bytes, count, err := lockNamespace(ctx, tx, n.ns)
		if err != nil {
			return err
		}
		old, err := n.committed(ctx, tx, key, true)
		if errors.Is(err, module.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE core.storage_objects SET state = 'deleting', updated_at = now() WHERE id = $1`, old.ID); err != nil {
			return err
		}
		nb, no := max(bytes-old.Size, 0), max(count-1, 0)
		if _, err := tx.Exec(ctx, `UPDATE core.storage_namespaces SET bytes = $2, objects = $3 WHERE namespace = $1`, n.ns, nb, no); err != nil {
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
		return nil
	})
	if err != nil {
		return err
	}
	if gone != uuid.Nil {
		n.s.discard(context.WithoutCancel(ctx), gone)
	}
	return nil
}

// AuditDelete is the core audit action of Storage.Delete.
const AuditDelete = "storage.object.delete"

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
		WHERE namespace = $1 AND state = 'committed' AND key LIKE $2 AND key > $3 ORDER BY key COLLATE "C" LIMIT $4`,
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

// Reconcile finishes interrupted writes: pending rows older than PendingTTL (an upload that crashed) and deleting
// rows (a replaced or deleted object whose bytes were not removed) lose their bytes, then their row. It returns the
// number of rows removed (at most limit).
func (s *Service) Reconcile(ctx context.Context, limit int) (int, error) {
	if s.DB == nil || s.Blobs == nil {
		return 0, nil
	}
	ttl := s.PendingTTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	rows, err := s.DB.Query(ctx, `SELECT id FROM core.storage_objects
		WHERE (state = 'pending' AND updated_at < $1) OR (state = 'deleting' AND updated_at < $2)
		ORDER BY updated_at LIMIT $3`, s.now().Add(-ttl), s.now().Add(-time.Minute), limit)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		if err := s.Blobs.Delete(ctx, id); err != nil {
			metrics.StorageReconciled.WithLabelValues("error").Inc()
			s.log().Warn("storage.reconcile: blob delete failed", "id", id, "err", err)
			continue
		}
		tag, err := s.DB.Exec(ctx, `DELETE FROM core.storage_objects WHERE id = $1 AND state <> 'committed'`, id)
		if err != nil {
			metrics.StorageReconciled.WithLabelValues("error").Inc()
			continue
		}
		if tag.RowsAffected() > 0 {
			done++
			metrics.StorageReconciled.WithLabelValues("removed").Inc()
		}
	}
	return done, nil
}
