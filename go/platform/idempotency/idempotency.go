// Package idempotency implements Idempotency-Key persistence and replay (PLT-05, spec 5.2).
// Keys are stored for 24 hours bound to SHA-256(caller, method, path, body).
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

const (
	DefaultTTL   = 24 * time.Hour
	DefaultLease = 90 * time.Second
	HeaderKey    = "Idempotency-Key"
	HeaderReplay = "Idempotent-Replayed"

	// headerBodyOmitted marks a stored record whose response exceeded Options.MaxResponse (never sent to a client).
	headerBodyOmitted = "X-Idempotency-Body-Omitted"
	// headerNotStored marks the completion of a module.NoReplayStore route: no response was kept (never sent to a client).
	headerNotStored = "X-Idempotency-Not-Stored"
)

type Status string

const (
	StatusInProgress Status = "in_progress"
	StatusCompleted  Status = "completed"
)

type Record struct {
	CallerKey       string
	Key             string
	Fingerprint     []byte
	Status          Status
	ResponseStatus  int
	ResponseHeaders http.Header
	ResponseBody    []byte
	CreatedAt       time.Time
	ExpiresAt       time.Time
}

// Store abstracts Postgres or in-memory persistence for idempotency records.
type Store interface {
	// Begin attempts to acquire (callerKey, key) with fingerprint.
	// Returns (nil, true, nil) when acquired as new in_progress.
	// Returns (existing, false, nil) when an unexpired record already exists.
	Begin(ctx context.Context, callerKey, key string, fingerprint []byte, now time.Time, ttl time.Duration) (existing *Record, acquired bool, err error)
	Complete(ctx context.Context, callerKey, key string, status int, headers http.Header, body []byte, expiresAt time.Time) error
	Abort(ctx context.Context, callerKey, key string) error
	Cleanup(ctx context.Context, now time.Time) (int64, error)
}

// leaseStore is implemented by the stores of this package (EXTERNAL-7 4.6). The in_progress marker is a short lease the
// running request renews, so a process killed by SIGKILL blocks its key for at most Options.Lease instead of the TTL; the
// acquisition time fences a request that lost its lease from overwriting the one that took the key over. Any other Store
// keeps the plain contract: in_progress lasts the whole TTL.
type leaseStore interface {
	renewLease(ctx context.Context, callerKey, key string, acquiredAt, expiresAt time.Time) (held bool, err error)
	completeLease(ctx context.Context, callerKey, key string, acquiredAt time.Time, status int, headers http.Header, body []byte, expiresAt time.Time) error
	abortLease(ctx context.Context, callerKey, key string, acquiredAt time.Time) error
}

// PGStore persists idempotency keys in core.idempotency_keys.
type PGStore struct {
	pool *pgxpool.Pool
}

func NewPGStore(pool *pgxpool.Pool) *PGStore { return &PGStore{pool: pool} }

func (s *PGStore) Begin(ctx context.Context, callerKey, key string, fingerprint []byte, now time.Time, ttl time.Duration) (*Record, bool, error) {
	expiresAt := now.Add(ttl)
	for attempt := 0; attempt < 3; attempt++ {
		// One statement (spec 9.2 SQL budget): insert, or take over an expired entry of this exact key so reuse after
		// 24h succeeds cleanly; a live entry is left alone (0 rows) and read below.
		tag, err := s.pool.Exec(ctx,
			`INSERT INTO core.idempotency_keys (caller_key, key, fingerprint, status, created_at, expires_at)
			 VALUES ($1, $2, $3, 'in_progress', $4, $5)
			 ON CONFLICT (caller_key, key) DO UPDATE
			   SET fingerprint = EXCLUDED.fingerprint, status = 'in_progress', response_status = NULL, response_headers = NULL,
			       response_body = NULL, created_at = EXCLUDED.created_at, expires_at = EXCLUDED.expires_at
			   WHERE core.idempotency_keys.expires_at <= EXCLUDED.created_at`,
			callerKey, key, fingerprint, now, expiresAt,
		)
		if err != nil {
			return nil, false, err
		}
		if tag.RowsAffected() == 1 {
			return nil, true, nil
		}
		var rec Record
		var statusStr string
		var respStatus *int
		var hdrJSON []byte
		err = s.pool.QueryRow(ctx,
			`SELECT caller_key, key, fingerprint, status, response_status, response_headers, response_body, created_at, expires_at
			 FROM core.idempotency_keys
			 WHERE caller_key = $1 AND key = $2`,
			callerKey, key,
		).Scan(&rec.CallerKey, &rec.Key, &rec.Fingerprint, &statusStr, &respStatus, &hdrJSON, &rec.ResponseBody, &rec.CreatedAt, &rec.ExpiresAt)
		if db.IsNoRows(err) {
			// Raced with Abort/Delete; retry acquisition.
			continue
		}
		if err != nil {
			return nil, false, err
		}
		rec.Status = Status(statusStr)
		if respStatus != nil {
			rec.ResponseStatus = *respStatus
		}
		rec.ResponseHeaders = besteffort.Decode[http.Header](ctx, "idempotency.response_headers", hdrJSON)
		return &rec, false, nil
	}
	return nil, false, errors.New("idempotency key acquisition contention")
}

func (s *PGStore) Complete(ctx context.Context, callerKey, key string, status int, headers http.Header, body []byte, expiresAt time.Time) error {
	hdrJSON, err := json.Marshal(cloneReplayHeaders(headers))
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE core.idempotency_keys
		 SET status = 'completed', response_status = $3, response_headers = $4, response_body = $5, expires_at = $6
		 WHERE caller_key = $1 AND key = $2`,
		callerKey, key, status, hdrJSON, body, expiresAt,
	)
	return err
}

func (s *PGStore) Abort(ctx context.Context, callerKey, key string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM core.idempotency_keys WHERE caller_key = $1 AND key = $2 AND status = 'in_progress'`,
		callerKey, key,
	)
	return err
}

func (s *PGStore) renewLease(ctx context.Context, callerKey, key string, acquiredAt, expiresAt time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE core.idempotency_keys SET expires_at = $4 WHERE caller_key = $1 AND key = $2 AND created_at = $3 AND status = 'in_progress'`,
		callerKey, key, acquiredAt, expiresAt)
	return err == nil && tag.RowsAffected() == 1, err
}

func (s *PGStore) completeLease(ctx context.Context, callerKey, key string, acquiredAt time.Time, status int, headers http.Header, body []byte, expiresAt time.Time) error {
	hdrJSON, err := json.Marshal(cloneReplayHeaders(headers))
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE core.idempotency_keys
		 SET status = 'completed', response_status = $4, response_headers = $5, response_body = $6, expires_at = $7
		 WHERE caller_key = $1 AND key = $2 AND created_at = $3 AND status = 'in_progress'`,
		callerKey, key, acquiredAt, status, hdrJSON, body, expiresAt)
	return err
}

func (s *PGStore) abortLease(ctx context.Context, callerKey, key string, acquiredAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM core.idempotency_keys WHERE caller_key = $1 AND key = $2 AND created_at = $3 AND status = 'in_progress'`,
		callerKey, key, acquiredAt)
	return err
}

func (s *PGStore) Cleanup(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM core.idempotency_keys WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// MemoryStore is an in-memory Store safe for concurrent use (unit tests / dev).
type MemoryStore struct {
	mu   sync.Mutex
	recs map[string]*Record
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{recs: map[string]*Record{}}
}

func memKey(caller, key string) string { return caller + "\x00" + key }

func (m *MemoryStore) Begin(_ context.Context, callerKey, key string, fingerprint []byte, now time.Time, ttl time.Duration) (*Record, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mk := memKey(callerKey, key)
	if cur, ok := m.recs[mk]; ok && cur.ExpiresAt.After(now) {
		cp := *cur
		cp.Fingerprint = bytes.Clone(cur.Fingerprint)
		cp.ResponseBody = bytes.Clone(cur.ResponseBody)
		cp.ResponseHeaders = cur.ResponseHeaders.Clone()
		return &cp, false, nil
	}
	m.recs[mk] = &Record{
		CallerKey:   callerKey,
		Key:         key,
		Fingerprint: bytes.Clone(fingerprint),
		Status:      StatusInProgress,
		CreatedAt:   now,
		ExpiresAt:   now.Add(ttl),
	}
	return nil, true, nil
}

func (m *MemoryStore) Complete(_ context.Context, callerKey, key string, status int, headers http.Header, body []byte, expiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.recs[memKey(callerKey, key)]; ok {
		cur.Status = StatusCompleted
		cur.ResponseStatus = status
		cur.ResponseHeaders = cloneReplayHeaders(headers)
		cur.ResponseBody = bytes.Clone(body)
		cur.ExpiresAt = expiresAt
	}
	return nil
}

func (m *MemoryStore) Abort(_ context.Context, callerKey, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	mk := memKey(callerKey, key)
	if cur, ok := m.recs[mk]; ok && cur.Status == StatusInProgress {
		delete(m.recs, mk)
	}
	return nil
}

// leased returns the in_progress record acquired at acquiredAt, nil when the lease is gone. Call it with mu held.
func (m *MemoryStore) leased(callerKey, key string, acquiredAt time.Time) *Record {
	if cur, ok := m.recs[memKey(callerKey, key)]; ok && cur.Status == StatusInProgress && cur.CreatedAt.Equal(acquiredAt) {
		return cur
	}
	return nil
}

func (m *MemoryStore) renewLease(_ context.Context, callerKey, key string, acquiredAt, expiresAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.leased(callerKey, key, acquiredAt)
	if cur == nil {
		return false, nil
	}
	cur.ExpiresAt = expiresAt
	return true, nil
}

func (m *MemoryStore) completeLease(ctx context.Context, callerKey, key string, acquiredAt time.Time, status int, headers http.Header, body []byte, expiresAt time.Time) error {
	m.mu.Lock()
	held := m.leased(callerKey, key, acquiredAt) != nil
	m.mu.Unlock()
	if !held {
		return nil
	}
	return m.Complete(ctx, callerKey, key, status, headers, body, expiresAt)
}

func (m *MemoryStore) abortLease(_ context.Context, callerKey, key string, acquiredAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.leased(callerKey, key, acquiredAt) != nil {
		delete(m.recs, memKey(callerKey, key))
	}
	return nil
}

func (m *MemoryStore) Cleanup(_ context.Context, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for k, v := range m.recs {
		if !v.ExpiresAt.After(now) {
			delete(m.recs, k)
			n++
		}
	}
	return n, nil
}

// secretPathSuffixes are the routes whose 2xx responses contain one-time secrets (SECREV-M1). The core routes also set
// module.NoReplayStore (COR-12), which takes precedence; the list stays as defence in depth for routes without it.
var secretPathSuffixes = []string{"/api-tokens", "/scim-tokens", "/tokens", "/mfa-factors", "/recovery-codes:regenerate"}

// carriesSecret reports whether the response must not be stored: only the known secret-issuing routes (W4: a bare
// Cache-Control no-store is the API default and must not disable idempotency for /imports, /exports, /settings...).
func carriesSecret(r *http.Request, _ http.Header) bool {
	if r.Method != http.MethodPost {
		return false
	}
	p := strings.TrimRight(r.URL.Path, "/")
	for _, suf := range secretPathSuffixes {
		if strings.HasSuffix(p, suf) {
			return true
		}
	}
	return false
}

type Options struct {
	TTL     time.Duration
	MaxBody int64 // JSON bodies are buffered up to this size (default 1 MB)
	// MaxUploadBody caps non-JSON bodies (multipart/CSV uploads), which are hashed as a stream and spooled to a temp
	// file instead of RAM (default 11 MB: 10 MB file + multipart framing).
	MaxUploadBody int64
	// MaxResponse caps the response kept for replay (default 1 MB). A longer one is streamed to the client and only its
	// completion is recorded: a retry then answers 422 idempotency_key_reused instead of running the operation again.
	MaxResponse int64
	// Lease is how long a key stays in progress after its process died (default 90 s); a live request renews it.
	Lease time.Duration
	Now   func() time.Time
	// CallerFn identifies the caller; "" means anonymous, for which the Idempotency-Key is ignored (EXT3). It must tell
	// API tokens of one owner apart: they may hold fewer permissions than the owner.
	CallerFn func(r *http.Request) string
}

// Middleware enforces Idempotency-Key semantics when the header is provided on mutating requests (spec 5.2).
func Middleware(store Store, opts ...Options) func(http.Handler) http.Handler {
	cfg := Options{
		TTL:           DefaultTTL,
		MaxBody:       httpx.MaxBody,
		MaxUploadBody: 11 << 20,
		MaxResponse:   1 << 20,
		Lease:         DefaultLease,
		Now:           func() time.Time { return time.Now().UTC() },
	}
	if len(opts) > 0 {
		o := opts[0]
		if o.TTL > 0 {
			cfg.TTL = o.TTL
		}
		if o.MaxBody > 0 {
			cfg.MaxBody = o.MaxBody
		}
		if o.MaxUploadBody > 0 {
			cfg.MaxUploadBody = o.MaxUploadBody
		}
		if o.MaxResponse > 0 {
			cfg.MaxResponse = o.MaxResponse
		}
		if o.Lease > 0 {
			cfg.Lease = o.Lease
		}
		if o.Now != nil {
			cfg.Now = o.Now
		}
		cfg.CallerFn = o.CallerFn
	}
	if cfg.CallerFn == nil {
		cfg.CallerFn = defaultCallerKey
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rawKey := strings.TrimSpace(r.Header.Get(HeaderKey))
			if rawKey == "" {
				next.ServeHTTP(w, r)
				return
			}
			// Only applies to mutating requests (POST, PUT, PATCH, DELETE).
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			parsedKey, err := uuid.Parse(rawKey)
			if err != nil {
				apierr.Write(w, r, apierr.InvalidRequest("Idempotency-Key must be a valid UUID"))
				return
			}
			key := parsedKey.String()

			// EXT3: /auth/* responses (login, MFA enrolment with the TOTP secret, recovery codes, password reset) and
			// anonymous callers (who would share a RemoteAddr-based key behind a proxy) are never stored or replayed:
			// the key is ignored and the request runs as is.
			caller := cfg.CallerFn(r)
			if caller == "" || strings.Contains(r.URL.Path, "/auth/") {
				next.ServeHTTP(w, r)
				return
			}

			fpBody, cleanup, err := readBody(r, cfg)
			if err != nil {
				var mbe *http.MaxBytesError
				if errors.Is(err, errTooLarge) || errors.As(err, &mbe) {
					apierr.Write(w, r, apierr.PayloadTooLarge())
					return
				}
				apierr.Write(w, r, apierr.InvalidRequest("Cannot read the request body").WithCause(err))
				return
			}
			defer cleanup()

			fp := fpBody(caller)
			now := cfg.Now().Truncate(time.Microsecond) // the fencing token must survive a timestamptz round trip
			ls, leased := store.(leaseStore)
			hold := cfg.TTL
			if leased {
				hold = min(cfg.Lease, cfg.TTL)
			}

			existing, acquired, err := store.Begin(r.Context(), caller, key, fp, now, hold)
			if err != nil {
				apierr.Write(w, r, apierr.Internal(err))
				return
			}
			if !acquired {
				if !bytes.Equal(existing.Fingerprint, fp) {
					apierr.Write(w, r, apierr.IdempotencyKeyReused())
					return
				}
				if existing.Status == StatusInProgress {
					apierr.Write(w, r, apierr.IdempotencyKeyInProgress())
					return
				}
				if existing.ResponseHeaders.Get(headerNotStored) != "" {
					apierr.Write(w, r, apierr.IdempotencyKeyReused().
						WithDetail("The request with this key already completed; its response is not stored for replay. Use a new key to run it again"))
					return
				}
				if existing.ResponseHeaders.Get(headerBodyOmitted) != "" {
					apierr.Write(w, r, apierr.IdempotencyKeyReused().
						WithDetail("The request with this key already completed; its response was too large to be replayed"))
					return
				}
				for hk, vals := range existing.ResponseHeaders {
					for _, v := range vals {
						w.Header().Add(hk, v)
					}
				}
				w.Header().Set(HeaderReplay, "true")
				status := existing.ResponseStatus
				if status == 0 {
					status = http.StatusOK
				}
				w.WriteHeader(status)
				if len(existing.ResponseBody) > 0 {
					_, _ = w.Write(existing.ResponseBody) // #nosec G705 -- replays the stored API response with its content type
				}
				return
			}

			stop := func() {}
			abort, complete := store.Abort, store.Complete
			if leased {
				stop = keepLease(r.Context(), ls, caller, key, now, cfg)
				abort = func(ctx context.Context, caller, key string) error { return ls.abortLease(ctx, caller, key, now) }
				complete = func(ctx context.Context, caller, key string, status int, h http.Header, body []byte, exp time.Time) error {
					return ls.completeLease(ctx, caller, key, now, status, h, body, exp)
				}
			}
			rec := &captureWriter{w: w, header: make(http.Header), max: cfg.MaxResponse}
			completed := false
			defer func() {
				stop()
				if !completed {
					abortCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
					defer cancel()
					besteffort.Do(abortCtx, besteffort.OpIdempotencyAbort, abort(abortCtx, caller, key))
				}
			}()

			next.ServeHTTP(rec, r)
			stop()
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}

			// Do not cache 5xx responses so transient server failures remain safely retryable. Nor 401/403/429 (P5):
			// they are a decision about the caller at that moment, not the outcome of the operation. The client retries
			// a 403 reauth_required with the same key right after re-authenticating; replaying the stored 403 would
			// make every elevated write fail once. Nor 412/428: the request was refused because of its If-Match, which is
			// not part of the fingerprint, so a retry with the current ETag must run.
			finCtx, finCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
			defer finCancel()
			completed = true
			noStore := actorctx.NoReplayStore(r.Context())
			// The markers are the middleware's own: a handler setting them must not change how its key replays.
			rec.header.Del(headerBodyOmitted)
			rec.header.Del(headerNotStored)
			switch {
			case status >= 500 || status == http.StatusUnauthorized || status == http.StatusForbidden ||
				status == http.StatusTooManyRequests ||
				status == http.StatusPreconditionFailed || status == http.StatusPreconditionRequired:
				besteffort.Do(finCtx, besteffort.OpIdempotencyAbort, abort(finCtx, caller, key))
			case noStore && status >= 200 && status < 300:
				// COR-12: a module.NoReplayStore route records only that the key completed and its status, never the
				// response headers or body, so a retry with this key answers 422 instead of replaying a secret or
				// minting another one.
				besteffort.Do(finCtx, besteffort.OpIdempotencyDone,
					complete(finCtx, caller, key, status, http.Header{headerNotStored: {"1"}}, nil, now.Add(cfg.TTL)))
			case noStore || carriesSecret(r, rec.header):
				// A failed NoReplayStore request ran nothing worth guarding: drop the key so a retry runs again.
				// SECREV-M1 (defence in depth for routes without the option): never persist responses that carry
				// one-time secrets (API tokens, TOTP secrets, recovery codes). The in-progress marker is dropped, so a
				// retry re-executes instead of replaying a stored secret.
				besteffort.Do(finCtx, besteffort.OpIdempotencyAbort, abort(finCtx, caller, key))
			case rec.streamed:
				besteffort.Do(finCtx, besteffort.OpIdempotencyDone,
					complete(finCtx, caller, key, status, http.Header{headerBodyOmitted: {"1"}}, nil, now.Add(cfg.TTL)))
			default:
				besteffort.Do(finCtx, besteffort.OpIdempotencyDone,
					complete(finCtx, caller, key, status, rec.header, rec.buf.Bytes(), now.Add(cfg.TTL)))
			}
			rec.flush(status)
		})
	}
}

// keepLease renews the in_progress marker while the request runs. The returned stop waits for the renewer to end, so no
// renewal races with the completion; it may be called twice.
func keepLease(ctx context.Context, ls leaseStore, caller, key string, acquiredAt time.Time, cfg Options) (stop func()) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(max(cfg.Lease/3, time.Millisecond))
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			rctx, rcancel := context.WithTimeout(ctx, 5*time.Second)
			held, err := ls.renewLease(rctx, caller, key, acquiredAt, cfg.Now().Add(cfg.Lease))
			rcancel()
			if err == nil && !held {
				return // taken over after an outage longer than the lease; the fenced completion is a no-op
			}
		}
	}()
	return func() { cancel(); <-done }
}

var errTooLarge = errors.New("idempotency: body too large")

// readBody returns a fingerprint function over the request body and restores r.Body. JSON bodies are buffered (<= MaxBody);
// other content types (multipart/CSV uploads) are hashed while streaming into a temp file, so memory stays O(1).
func readBody(r *http.Request, cfg Options) (func(caller string) []byte, func(), error) {
	noop := func() {}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if ct == "" || strings.Contains(ct, "json") || r.Body == nil || r.Body == http.NoBody {
		body, err := io.ReadAll(io.LimitReader(r.Body, cfg.MaxBody+1))
		if err != nil {
			return nil, noop, err
		}
		if int64(len(body)) > cfg.MaxBody {
			return nil, noop, errTooLarge
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		return func(c string) []byte { return Fingerprint(c, r.Method, fingerprintTarget(r), body) }, noop, nil
	}
	f, err := os.CreateTemp("", "idem-*")
	if err != nil {
		return nil, noop, err
	}
	cleanup := func() { _ = f.Close(); _ = os.Remove(f.Name()) }
	bh := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, bh), io.LimitReader(r.Body, cfg.MaxUploadBody+1))
	if err != nil {
		cleanup()
		return nil, noop, err
	}
	if n > cfg.MaxUploadBody {
		cleanup()
		return nil, noop, errTooLarge
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, noop, err
	}
	sum := bh.Sum(nil)
	// R3: a multipart body is fingerprinted by its parts (names, file names, part content types and bytes), not its
	// raw bytes: a client retrying the same upload sends a new random boundary (browsers, XHR), which must replay
	// rather than be refused as idempotency_key_reused.
	if mt, params, perr := mime.ParseMediaType(r.Header.Get("Content-Type")); perr == nil && mt == "multipart/form-data" && params["boundary"] != "" {
		if d, ok := multipartDigest(f, params["boundary"]); ok {
			sum = d
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			cleanup()
			return nil, noop, err
		}
	}
	r.Body = io.NopCloser(f)
	return func(c string) []byte { return Fingerprint(c, r.Method, fingerprintTarget(r), sum) }, cleanup, nil
}

// multipartDigest hashes the parts of a spooled multipart body independently of its boundary; ok=false when the body
// does not parse (the raw-bytes hash is kept).
func multipartDigest(f io.Reader, boundary string) ([]byte, bool) {
	h := sha256.New()
	h.Write([]byte("multipart-v1\x00"))
	mr := multipart.NewReader(f, boundary)
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return h.Sum(nil), true
		}
		if err != nil {
			return nil, false
		}
		for _, k := range []string{p.FormName(), p.FileName(), p.Header.Get("Content-Type")} {
			h.Write([]byte(k))
			h.Write([]byte{0})
		}
		var n [8]byte
		c, err := io.Copy(h, p)
		if err != nil {
			return nil, false
		}
		binary.BigEndian.PutUint64(n[:], uint64(c))
		h.Write(n[:])
	}
}

// Fingerprint computes SHA-256(caller, method, path, body) per spec 5.2; the middleware passes the path with its raw
// query string (fingerprintTarget).
func Fingerprint(caller, method, path string, body []byte) []byte {
	h := sha256.New()
	h.Write([]byte(caller))
	h.Write([]byte{0})
	h.Write([]byte(method))
	h.Write([]byte{0})
	h.Write([]byte(path))
	h.Write([]byte{0})
	h.Write(body)
	return h.Sum(nil)
}

// fingerprintTarget is the path plus the raw query string: the same key replayed with another query (?dry_run=true,
// ?mode=...) is a different request (422 idempotency_key_reused), not a replay (O1 C). A request without a query
// keeps the bare path, so fingerprints stored before the change still match.
func fingerprintTarget(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return r.URL.Path
	}
	return r.URL.Path + "?" + r.URL.RawQuery
}

// defaultCallerKey is the actor of the request, plus the API token it used: a token may hold fewer permissions than its
// owner and must not replay what the owner, or another token, received (EXTERNAL-7 #9). A browser session adds nothing, so
// a retry after signing in again still replays. The token appears only as a truncated, domain-separated hash.
func defaultCallerKey(r *http.Request) string {
	a, ok := module.ActorFrom(r.Context())
	if !ok {
		return "" // anonymous: idempotency does not apply (EXT3)
	}
	caller := a.SubjectType + ":" + a.ID.String()
	if h := r.Header.Get("Authorization"); h != "" {
		sum := sha256.Sum256([]byte("webkit-idempotency-caller\x00" + h))
		caller += ":" + hex.EncodeToString(sum[:16])
	}
	return caller
}

func cloneReplayHeaders(h http.Header) http.Header {
	out := make(http.Header)
	for k, vals := range h {
		lk := strings.ToLower(k)
		switch lk {
		case "content-type", "location", "etag", "cache-control", "allow", "retry-after", "www-authenticate",
			strings.ToLower(headerBodyOmitted), strings.ToLower(headerNotStored):
			cp := make([]string, len(vals))
			copy(cp, vals)
			out[k] = cp
		}
	}
	return out
}

// captureWriter buffers the response until it is stored. Beyond max bytes it gives up on replay and streams to w, so one
// large response cannot hold an unbounded buffer.
type captureWriter struct {
	w        http.ResponseWriter
	header   http.Header
	status   int
	buf      bytes.Buffer
	max      int64
	streamed bool
}

func (c *captureWriter) Header() http.Header { return c.header }
func (c *captureWriter) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
}
func (c *captureWriter) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if !c.streamed && int64(c.buf.Len()+len(p)) > c.max {
		c.flush(c.status)
		c.streamed, c.buf = true, bytes.Buffer{}
	}
	if c.streamed {
		return c.w.Write(p)
	}
	return c.buf.Write(p)
}

// flush sends the buffered response; nothing is left to send once it was streamed.
func (c *captureWriter) flush(status int) {
	if c.streamed {
		return
	}
	for hk, vals := range c.header {
		for _, v := range vals {
			c.w.Header().Add(hk, v)
		}
	}
	c.w.WriteHeader(status)
	if c.buf.Len() > 0 {
		_, _ = c.w.Write(c.buf.Bytes()) // #nosec G705 -- passes the API response through
	}
}
