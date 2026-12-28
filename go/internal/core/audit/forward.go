package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// ForwardSubscription is the outbox subscription that delivers core.audit.recorded to audit.forward (AUD-05).
const ForwardSubscription = "audit.forward"

// ForwardSchema is the "schema" member of every forwarded line.
const ForwardSchema = "webkit.audit.v1"

// ForwardConfig is the audit.forward* configuration (AUD-05). See docs/en/guides/audit-forward.md.
type ForwardConfig struct {
	Destination string        // audit.forward: "" (off) | "stdout" | "http://..." | "https://..."
	IncludePII  bool          // audit.forward_include_pii: add actor name/email, IP, user agent (audit_pii)
	BatchSize   int           // audit.forward_batch_size (default 100, 1..1000)
	Timeout     time.Duration // audit.forward_timeout per HTTP attempt (default 10s)
	MaxAttempts int           // audit.forward_max_attempts before a delivery is dead-lettered (default 10)
	TLSVerify   bool          // audit.forward_tls_verify (default true)
	CAFile      string        // audit.forward_ca_file: extra PEM CA bundle for an https destination
	AuthHeader  string        // audit.forward_auth_header: header name (default Authorization)
	AuthEnv     string        // audit.forward_auth_env: env var holding the header value (default WEBKIT_AUDIT_FORWARD_AUTH)
}

// configRoot is what ForwardConfigFrom reads (config.Root).
type configRoot interface {
	String(key, def string) string
	Bool(key string, def bool) bool
	Int(key string, def int) int
	Duration(key string, def time.Duration) time.Duration
}

// ForwardConfigFrom reads the audit.forward* keys and validates them.
func ForwardConfigFrom(c configRoot) (ForwardConfig, error) {
	fc := ForwardConfig{
		Destination: strings.TrimSpace(c.String("audit.forward", "")),
		IncludePII:  c.Bool("audit.forward_include_pii", false),
		BatchSize:   c.Int("audit.forward_batch_size", 100),
		Timeout:     c.Duration("audit.forward_timeout", 10*time.Second),
		MaxAttempts: c.Int("audit.forward_max_attempts", 10),
		TLSVerify:   c.Bool("audit.forward_tls_verify", true),
		CAFile:      c.String("audit.forward_ca_file", ""),
		AuthHeader:  c.String("audit.forward_auth_header", "Authorization"),
		AuthEnv:     c.String("audit.forward_auth_env", "WEBKIT_AUDIT_FORWARD_AUTH"),
	}
	return fc, fc.validate()
}

func (fc ForwardConfig) validate() error {
	switch {
	case fc.Destination == "" || fc.Destination == "stdout":
	case strings.HasPrefix(fc.Destination, "http://") || strings.HasPrefix(fc.Destination, "https://"):
		if u, err := url.Parse(fc.Destination); err != nil || u.Host == "" {
			return fmt.Errorf("audit.forward: invalid URL %q", fc.Destination)
		}
	default:
		return fmt.Errorf("audit.forward must be empty, \"stdout\" or an http(s):// URL, got %q", fc.Destination)
	}
	if fc.BatchSize < 1 || fc.BatchSize > 1000 {
		return errors.New("audit.forward_batch_size must be within 1..1000")
	}
	if fc.Timeout <= 0 {
		return errors.New("audit.forward_timeout must be > 0")
	}
	if fc.MaxAttempts < 1 {
		return errors.New("audit.forward_max_attempts must be >= 1")
	}
	return nil
}

// Forwarder delivers audit events to the audit.forward destination as JSON lines (AUD-05). Delivery is
// at-least-once: the outbox retries a failed batch with backoff and dead-letters it after MaxAttempts; every line
// carries idempotency_key = the audit event id, so the receiver deduplicates.
type Forwarder struct {
	cfg   ForwardConfig
	db    store.DBTX
	out   io.Writer // stdout sink (tests replace it)
	mu    sync.Mutex
	http  *http.Client
	host  string
	sleep func(context.Context, time.Duration) error
}

// NewForwarder builds the forwarder of cfg (nil when cfg.Destination is empty).
func NewForwarder(cfg ForwardConfig, dbtx store.DBTX) (*Forwarder, error) {
	if cfg.Destination == "" {
		return nil, nil
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	f := &Forwarder{cfg: cfg, db: dbtx, out: os.Stdout, sleep: sleepCtx}
	if h, err := os.Hostname(); err == nil {
		f.host = h
	}
	if cfg.Destination != "stdout" {
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !cfg.TLSVerify} // #nosec G402 -- opt-out documented, default verifies
		if cfg.CAFile != "" {
			pem, err := os.ReadFile(cfg.CAFile)
			if err != nil {
				return nil, fmt.Errorf("audit.forward_ca_file: %w", err)
			}
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(pem) {
				return nil, errors.New("audit.forward_ca_file: no PEM certificate found")
			}
			tlsCfg.RootCAs = pool
		}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = tlsCfg
		f.http = &http.Client{Transport: tr, Timeout: cfg.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return f, nil
}

// SetOutput replaces the stdout sink (tests).
func (f *Forwarder) SetOutput(w io.Writer) { f.mu.Lock(); f.out = w; f.mu.Unlock() }

type forwardLine struct {
	Schema         string    `json:"schema"`
	Source         string    `json:"source"`
	Host           string    `json:"host,omitempty"`
	IdempotencyKey uuid.UUID `json:"idempotency_key"`
	Event          Event     `json:"event"`
}

// Forward delivers the audit events named by a batch of core.audit.recorded outbox events. An event whose audit row
// no longer exists (partition dropped past retention) is skipped.
func (f *Forwarder) Forward(ctx context.Context, evs []module.Event) error {
	want := make([]uuid.UUID, 0, len(evs)) // in delivery order
	rows := make(map[uuid.UUID]store.GetEventRow, len(evs))
	q := store.New(f.db)
	var keyIDs []uuid.UUID
	var keyAts []time.Time
	var unkeyed []uuid.UUID // payload without occurred_at
	for _, ev := range evs {
		var d struct {
			ID         uuid.UUID `json:"id"`
			OccurredAt time.Time `json:"occurred_at"`
		}
		if err := json.Unmarshal(ev.Data, &d); err != nil || d.ID == uuid.Nil {
			slog.Warn("audit forward: malformed core.audit.recorded event skipped", "event_id", ev.ID.String())
			continue
		}
		want = append(want, d.ID)
		if d.OccurredAt.IsZero() {
			unkeyed = append(unkeyed, d.ID)
		} else {
			keyIDs, keyAts = append(keyIDs, d.ID), append(keyAts, d.OccurredAt)
		}
	}
	loadErr := func(err error) error {
		metrics.AuditForwardFailures.WithLabelValues("load").Inc()
		return fmt.Errorf("audit forward: load %d events: %w", len(want), err)
	}
	if len(keyIDs) > 0 {
		found, err := q.EventsForForward(ctx, store.EventsForForwardParams{Ids: keyIDs, Ats: keyAts})
		if err != nil {
			return loadErr(err)
		}
		for _, r := range found {
			rows[r.ID] = store.GetEventRow(r)
		}
	}
	for _, id := range unkeyed {
		r, err := q.GetEvent(ctx, id)
		if db.IsNoRows(err) {
			continue
		}
		if err != nil {
			return loadErr(err)
		}
		rows[id] = r
	}
	var body bytes.Buffer
	ids := make([]string, 0, len(want))
	for _, id := range want {
		row, ok := rows[id]
		if !ok {
			slog.Warn("audit forward: audit event not found, skipped", "audit_event_id", id.String())
			continue
		}
		e := eventFromRow(row)
		if !f.cfg.IncludePII {
			e.IP, e.UserAgent, e.ActorName, e.ActorEmail = "", "", "", ""
		}
		line, err := json.Marshal(forwardLine{Schema: ForwardSchema, Source: "webkit", Host: f.host, IdempotencyKey: e.ID, Event: e})
		if err != nil {
			return err
		}
		body.Write(line)
		body.WriteByte('\n')
		ids = append(ids, e.ID.String())
	}
	if len(ids) == 0 {
		return nil
	}
	var err error
	if f.cfg.Destination == "stdout" {
		f.mu.Lock()
		_, err = f.out.Write(body.Bytes())
		f.mu.Unlock()
		if err != nil {
			metrics.AuditForwardFailures.WithLabelValues("network").Inc()
		}
	} else {
		err = f.post(ctx, body.Bytes(), ids)
	}
	if err == nil {
		metrics.AuditForwarded.Add(float64(len(ids)))
	}
	return err
}

// postTries is the number of in-call attempts of one batch before the outbox backoff takes over.
const postTries = 3

// post sends one NDJSON batch, retrying network errors, 408, 429 and 5xx with jittered exponential backoff.
func (f *Forwarder) post(ctx context.Context, body []byte, ids []string) error {
	sum := sha256.Sum256([]byte(strings.Join(ids, ",")))
	key := hex.EncodeToString(sum[:])
	auth := ""
	if f.cfg.AuthEnv != "" {
		auth = os.Getenv(f.cfg.AuthEnv)
	}
	var last error
	for try := 0; try < postTries; try++ {
		if try > 0 {
			d := time.Duration(250<<(try-1))*time.Millisecond + time.Duration(rand.IntN(100))*time.Millisecond
			if err := f.sleep(ctx, d); err != nil {
				return err
			}
		}
		retry, err := f.postOnce(ctx, body, key, auth)
		if err == nil {
			return nil
		}
		last = err
		if !retry {
			break
		}
	}
	return last
}

func (f *Forwarder) postOnce(ctx context.Context, body []byte, key, auth string) (retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.cfg.Destination, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	req.Header.Set("Idempotency-Key", key)
	req.Header.Set("User-Agent", "webkit-audit-forwarder")
	if auth != "" {
		req.Header.Set(f.cfg.AuthHeader, auth)
	}
	resp, err := f.http.Do(req)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			metrics.AuditForwardFailures.WithLabelValues("timeout").Inc()
		} else {
			metrics.AuditForwardFailures.WithLabelValues("network").Inc()
		}
		return ctx.Err() == nil, fmt.Errorf("audit forward: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return false, nil
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout:
		metrics.AuditForwardFailures.WithLabelValues("http_5xx").Inc()
		return true, fmt.Errorf("audit forward: HTTP %d", resp.StatusCode)
	default:
		metrics.AuditForwardFailures.WithLabelValues("http_4xx").Inc()
		return false, fmt.Errorf("audit forward: HTTP %d", resp.StatusCode)
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// errForwardDisabled fails deliveries left in the outbox after audit.forward was turned off: they stay visible
// (retried, then dead-lettered) instead of being silently dropped.
var errForwardDisabled = errors.New("audit forward: audit.forward is not configured")

// handleForward is the outbox handler of ForwardSubscription.
func (s *Service) handleForward(ctx context.Context, evs []module.Event) error {
	s.mu.RLock()
	f := s.forwarder
	s.mu.RUnlock()
	if f == nil {
		metrics.AuditForwardFailures.WithLabelValues("disabled").Inc()
		return errForwardDisabled
	}
	return f.Forward(ctx, evs)
}

// Forwarder returns the installed forwarder (nil when audit.forward is off).
func (s *Service) Forwarder() *Forwarder {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.forwarder
}

// ForwardStats reads the audit.forward outbox state behind webkit_audit_outbox_*.
func (s *Service) ForwardStats(ctx context.Context) (metrics.AuditOutboxStats, error) {
	return s.forwardStats(ctx)
}

// SetForwarder installs f (nil turns forwarding off).
func (s *Service) SetForwarder(f *Forwarder) {
	s.mu.Lock()
	s.forwarder = f
	s.mu.Unlock()
}

// forwardStats backs webkit_audit_outbox_*.
func (s *Service) forwardStats(ctx context.Context) (metrics.AuditOutboxStats, error) {
	r, err := store.New(s.DB).ForwardOutboxStats(ctx)
	if err != nil {
		return metrics.AuditOutboxStats{}, err
	}
	return metrics.AuditOutboxStats{Pending: float64(r.Pending), DeadLetter: float64(r.DeadLetter), OldestSeconds: r.OldestSeconds}, nil
}

// Events subscribes the forwarder to core.audit.recorded (AUD-05). Deliveries are batched through the jobs
// dispatcher (SetBatchHandler, wired in Init); Handle is the single-event fallback.
func (m *Module) Events() []module.Subscription {
	return []module.Subscription{{
		Name:  ForwardSubscription,
		Event: "core.audit.recorded",
		Handle: func(ctx context.Context, e module.Event) error {
			return m.svc.handleForward(ctx, []module.Event{e})
		},
	}}
}
