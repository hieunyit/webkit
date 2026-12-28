// Package audit implements AUD-01..07: transactional append-only audit trail,
// audit_events/audit_pii split, field redaction, hash chain verification, query API, and export kind.
package audit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/api/coreapi"
	"github.com/hieunyit/webkit/go/internal/core/audit/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

const (
	ResultSuccess = "success"
	ResultFailure = "failure"
	ResultDenied  = "denied"

	MaxQueryDays = 92
	DefaultDays  = 7
)

type ctxKey int

const (
	uaKey ctxKey = iota + 1
	scopeKey
	actorInfoKey
)

type actorInfo struct {
	Name  string
	Email string
}

func WithUserAgent(ctx context.Context, ua string) context.Context {
	return context.WithValue(ctx, uaKey, ua)
}
func WithScope(ctx context.Context, s *module.ScopeRef) context.Context {
	return context.WithValue(ctx, scopeKey, s)
}

// WithBatchID, Deferred and WithDeferred live in go/internal/platform/auditport, so go/platform/batch can use them
// without importing this package (ARC-11). The names below keep the core callers unchanged.
func WithBatchID(ctx context.Context, id uuid.UUID) context.Context {
	return auditport.WithBatchID(ctx, id)
}

// Deferred is auditport.Deferred.
type Deferred = auditport.Deferred

// WithDeferred makes audit.Service.InTx buffer entries into d instead of writing them.
func WithDeferred(ctx context.Context, d *Deferred) context.Context {
	return auditport.WithDeferred(ctx, d)
}

// WriteDeferred writes a run of buffered entries (Deferred.Flush). Q1: every entry is prepared (redaction, digests)
// and the outbox events inserted before the chain head is locked; the head is then locked once and all core entries go
// out in one pgx batch, so the lock is held for two round trips plus commit whatever the entry count.
func (s *Service) WriteDeferred(tx pgx.Tx, entries []auditport.DeferredEntry) error {
	run := make([]prepared, 0, len(entries))
	for _, it := range entries {
		p, err := s.prepare(it.Ctx, it.Entry, it.Plugin)
		if err != nil {
			return err
		}
		run = append(run, p)
	}
	if err := s.appendPrepared(entries[0].Ctx, tx, run); err != nil {
		return err
	}
	countWritten(run)
	return nil
}

func WithActorInfo(ctx context.Context, name, email string) context.Context {
	return context.WithValue(ctx, actorInfoKey, actorInfo{Name: name, Email: email})
}

var forbiddenFragments = []string{
	"password", "passwd", "secret", "token", "private_key",
	"mfa_code", "recovery_code", "totp", "api_key", "credential",
	"authorization", "cookie", "session_id", "client_key", "csrf", "passphrase",
}

func isForbiddenKey(k string) bool {
	lk := strings.ToLower(k)
	for _, frag := range forbiddenFragments {
		if strings.Contains(lk, frag) {
			return true
		}
	}
	return false
}

// SanitizeChanges strips forbidden/sensitive fields recursively (AUD-04).
// If allowlist is non-empty, top-level keys outside allowlist are also dropped.
func SanitizeChanges(in map[string]any, allowlist ...string) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	var allowed map[string]struct{}
	if len(allowlist) > 0 {
		allowed = make(map[string]struct{}, len(allowlist))
		for _, k := range allowlist {
			allowed[k] = struct{}{}
		}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if isForbiddenKey(k) {
			continue
		}
		if allowed != nil {
			if _, ok := allowed[k]; !ok {
				continue
			}
		}
		out[k] = sanitizeValue(v)
	}
	return out
}

func sanitizeValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return SanitizeChanges(t)
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = sanitizeValue(item)
		}
		return out
	default:
		return v
	}
}

func ComputePIIDigest(key []byte, ip, ua, actorName, actorEmail string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(ip))
	mac.Write([]byte{0})
	mac.Write([]byte(ua))
	mac.Write([]byte{0})
	mac.Write([]byte(actorName))
	mac.Write([]byte{0})
	mac.Write([]byte(actorEmail))
	return mac.Sum(nil)
}

func ComputeEventHash(prevHash []byte, seq int64, occurredAt time.Time, actorType string, actorID *uuid.UUID,
	action, targetType string, targetID *uuid.UUID, result string, canonicalChanges []byte, piiDigest []byte) []byte {
	h := sha256.New()
	h.Write(prevHash)
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], uint64(seq))
	h.Write(sb[:])
	h.Write([]byte(occurredAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)))
	h.Write([]byte{0})
	h.Write([]byte(actorType))
	h.Write([]byte{0})
	if actorID != nil {
		h.Write(actorID[:])
	}
	h.Write([]byte{0})
	h.Write([]byte(action))
	h.Write([]byte{0})
	h.Write([]byte(targetType))
	h.Write([]byte{0})
	if targetID != nil {
		h.Write(targetID[:])
	}
	h.Write([]byte{0})
	h.Write([]byte(result))
	h.Write([]byte{0})
	h.Write(canonicalChanges)
	h.Write([]byte{0})
	h.Write(piiDigest)
	return h.Sum(nil)
}

// EventHashInput is what an audit event's keyed hash covers (SECREV M5): its columns except id and event_hash.
type EventHashInput struct {
	PrevHash         []byte
	Seq              int64
	OccurredAt       time.Time
	ActorType        string
	ActorID          *uuid.UUID
	SessionIDHash    []byte
	Action           string
	Module           string
	TargetType       string
	TargetID         *uuid.UUID
	ScopeModule      *string
	ScopeKind        *string
	ScopeID          *uuid.UUID
	Result           string
	CanonicalChanges []byte
	Reason           string
	BatchID          *uuid.UUID
	RequestID        string
	PIIDigest        []byte
}

// ComputeEventHashV2 is HMAC-SHA256(key, ...) over the previous hash and every stored column except id and event_hash.
// Fields are length-prefixed so no two different events share an encoding; nil and empty differ by a presence byte.
// Without the key (WEBKIT_KEYS_AUDIT_HMAC) an attacker who can write the table cannot recompute the chain.
func ComputeEventHashV2(key []byte, in EventHashInput) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("webkit-audit-chain-v2"))
	put := func(b []byte, present bool) {
		var lb [9]byte
		if present {
			lb[0] = 1
		}
		binary.BigEndian.PutUint64(lb[1:], uint64(len(b)))
		m.Write(lb[:])
		m.Write(b)
	}
	str := func(v string) { put([]byte(v), true) }
	pstr := func(v *string) {
		if v == nil {
			put(nil, false)
			return
		}
		put([]byte(*v), true)
	}
	pid := func(v *uuid.UUID) {
		if v == nil {
			put(nil, false)
			return
		}
		put(v[:], true)
	}
	put(in.PrevHash, true)
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], uint64(in.Seq))
	put(sb[:], true)
	str(in.OccurredAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano))
	str(in.ActorType)
	pid(in.ActorID)
	put(in.SessionIDHash, in.SessionIDHash != nil)
	str(in.Action)
	str(in.Module)
	str(in.TargetType)
	pid(in.TargetID)
	pstr(in.ScopeModule)
	pstr(in.ScopeKind)
	pid(in.ScopeID)
	str(in.Result)
	put(in.CanonicalChanges, true)
	str(in.Reason)
	pid(in.BatchID)
	str(in.RequestID)
	put(in.PIIDigest, in.PIIDigest != nil)
	return m.Sum(nil)
}

type Event struct {
	ID           uuid.UUID      `json:"id"`
	Seq          int64          `json:"seq"`
	OccurredAt   time.Time      `json:"occurred_at"`
	ActorType    string         `json:"actor_type"`
	ActorID      *uuid.UUID     `json:"actor_id,omitempty"`
	ActorName    string         `json:"actor_name,omitempty"`
	ActorEmail   string         `json:"actor_email,omitempty"`
	Action       string         `json:"action"`
	Module       string         `json:"module,omitempty"`
	TargetType   string         `json:"target_type,omitempty"`
	TargetID     *uuid.UUID     `json:"target_id,omitempty"`
	TargetName   string         `json:"-"` // display only: filled at read time by resolveTargetNames, never stored
	ScopeModule  string         `json:"scope_module,omitempty"`
	ScopeKind    string         `json:"scope_kind,omitempty"`
	ScopeID      *uuid.UUID     `json:"scope_id,omitempty"`
	Result       string         `json:"result"`
	Changes      map[string]any `json:"changes,omitempty"`
	Reason       string         `json:"reason,omitempty"`
	BatchID      *uuid.UUID     `json:"batch_id,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	IP           string         `json:"ip,omitempty"`
	UserAgent    string         `json:"user_agent,omitempty"`
	AnonymizedAt *time.Time     `json:"anonymized_at,omitempty"`
}

type ActionCatalogItem struct {
	Code   string      `json:"code"`
	Label  module.I18n `json:"label"`
	Module string      `json:"module"`
}

type VerifyMismatch struct {
	Seq     int64     `json:"seq"`
	EventID uuid.UUID `json:"event_id"`
	Reason  string    `json:"reason"`
}

type VerifyResult struct {
	Checked            int              `json:"checked"`
	Valid              bool             `json:"valid"`
	AcceptedAnonymized int              `json:"accepted_anonymized"`
	Mismatches         []VerifyMismatch `json:"mismatches,omitempty"`
	// HeadSeq / HeadHash are the chain head recorded in the database; publish them to an external anchor (SIEM,
	// object lock) so a later rewrite of both the tail and the head table is still detectable (AUD-07, SECREV M5).
	HeadSeq  int64  `json:"head_seq"`
	HeadHash string `json:"head_hash,omitempty"`
	// MismatchCount counts every mismatch, including those VerifyOptions.MaxMismatches left out of Mismatches.
	MismatchCount int `json:"mismatch_count,omitempty"`
	// RetentionGaps counts the holes in the chain accepted as left by partition retention (VerifyOptions).
	RetentionGaps int            `json:"retention_gaps,omitempty"`
	Anchors       []AnchorResult `json:"anchors,omitempty"`

	limit int // VerifyOptions.MaxMismatches
}

func (r *VerifyResult) fail(m VerifyMismatch) {
	r.Valid = false
	r.MismatchCount++
	if r.limit <= 0 || len(r.Mismatches) < r.limit {
		r.Mismatches = append(r.Mismatches, m)
	}
}

// Anchor is a chain position recorded outside the database (seq and event_hash of an earlier head).
type Anchor struct {
	Seq  int64
	Hash []byte
}

// Anchor statuses. AnchorRetired is not a mismatch, but that anchor proves nothing any more.
const (
	AnchorOK         = "ok"
	AnchorMismatch   = "mismatch"    // the row with that seq has another hash
	AnchorHeadBehind = "head_behind" // the chain head is below the anchor
	AnchorRowMissing = "row_missing" // the row is gone and retention does not explain it
	AnchorRetired    = "retired"     // the row is gone where partition retention removes rows
)

type AnchorResult struct {
	Seq    int64  `json:"seq"`
	Status string `json:"status"`
}

// VerifyOptions tunes VerifyChainWith; the zero value is VerifyChain.
type VerifyOptions struct {
	MaxMismatches int // mismatches kept in the result; 0 = all
	Anchors       []Anchor
	// RetentionMonths > 0 makes the check aware of partition retention; the core.audit.retention_months setting wins
	// over it, as in `partitions`. With 0, every hole is a mismatch and no anchor is retired.
	RetentionMonths int
}

// retentionSlack bounds the one hole retention leaves inside the chain. seq follows the chain head lock, occurred_at is
// stamped before it (long before for a queued plugin entry), so around midnight UTC of a month boundary an event of
// the old month can be chained after one of the new month. Dropping the old month then removes a row from the middle.
// Both rows around such a hole must be stamped within this slack of the boundary, which bounds what a deletion can
// hide behind it.
const retentionSlack = time.Hour

func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// scopeKeyRef names a scope kind: two modules may use the same kind, so it is always {module, kind}.
type scopeKeyRef struct {
	Module string
	Kind   string
}

type Service struct {
	DB             *pgxpool.Pool
	Tx             module.TxRunner
	Authz          module.Authz
	Users          module.UserReader
	Events         module.Events
	Clock          module.Clock
	HMACKey        []byte
	TamperEvidence bool
	ForwardEvents  bool
	Log            *slog.Logger // nil = slog.Default()
	// OnForged is called (outside the transaction) with the plugin id of a queued plugin entry whose entry MAC does
	// not verify (P7): the app feeds it to the plugin's breaker.
	OnForged func(plugin string)
	// OnDrainError is called when a queued plugin entry cannot be appended and is quarantined (P7 re-review).
	OnDrainError func(plugin string, err error)
	// PrevHMACKeys are previous audit HMAC keys (WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS, comma-separated) still accepted for
	// the entry MAC of queued plugin entries and by VerifyChain for the rows written before a key rotation; never used
	// to sign. Keep them as long as such rows exist, and as secret as the current key: they could forge history.
	PrevHMACKeys [][]byte

	mu             sync.RWMutex
	actions        []ActionCatalogItem
	actionModules  map[string]string
	actionFields   map[string][]string // AUD-04 allowlists declared with the actions (AuditAction.Fields)
	scopeProviders []scopeKeyRef
	forwarder      *Forwarder
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

// ErrNoHMACKey is returned when the audit HMAC key (env WEBKIT_KEYS_AUDIT_HMAC) is missing (AUD-07, SEC-06).
var ErrNoHMACKey = errors.New("audit: HMAC key missing (set env WEBKIT_KEYS_AUDIT_HMAC)")

// hmacKey returns the configured key; there is deliberately no built-in default.
func (s *Service) hmacKey() []byte { return s.HMACKey }

// ResolveHMACKey picks the audit HMAC key: env WEBKIT_KEYS_AUDIT_HMAC first, then the legacy config value.
// A missing key is an error in production (config.IsProductionEnv: "production", "prod", empty or an unknown value,
// any case) when tamper evidence is on;
// elsewhere an ephemeral random key is generated (chain verification only valid within that process).
func ResolveHMACKey(envVal, cfgVal, deployEnv string, tamperEvidence bool) ([]byte, error) {
	k := envVal
	if k == "" {
		k = cfgVal
	}
	if k != "" {
		if decoded, err := hex.DecodeString(k); err == nil && len(decoded) >= 16 {
			return decoded, nil
		}
		if len(k) < 16 {
			return nil, errors.New("audit: HMAC key too short (min 16 bytes)")
		}
		return []byte(k), nil
	}
	if tamperEvidence && config.IsProductionEnv(deployEnv) {
		return nil, ErrNoHMACKey
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// InTx writes an immutable audit_events row + audit_pii row in the caller's transaction (AUD-01..07).
func (s *Service) InTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
	return s.inTx(ctx, tx, e, "")
}

// InTxPlugin is InTx for plugin id, whose tx runs on the plugin's own login role (P2, pluginiso). Redaction, the
// keyed hash and the chain are computed here exactly as for the core; the row is written through
// core_api.audit_chain_head / core_api.audit_append (SECURITY DEFINER), which re-check the action prefix and allowlist,
// the AUD-04 field rules and the chain continuity. Differences from InTx: module is always id; AuditEntry.Fields can
// only narrow the allowlist the plugin declared with its action (the database enforces the declared one).
func (s *Service) InTxPlugin(ctx context.Context, tx pgx.Tx, id string, e module.AuditEntry) error {
	if id == "" {
		return errors.New("audit.InTxPlugin: plugin id is required")
	}
	return s.inTx(ctx, tx, e, id)
}

func (s *Service) inTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry, plugin string) error {
	if tx == nil {
		return errors.New("audit.InTx requires an active transaction")
	}
	if d := auditport.DeferredFrom(ctx); d != nil { // J1: appended at the end of the batch
		d.Add(s, auditport.DeferredEntry{Ctx: ctx, Entry: e, Plugin: plugin})
		return nil
	}
	p, err := s.prepare(ctx, e, plugin)
	if err != nil {
		return err
	}
	if err := s.appendPrepared(ctx, tx, []prepared{p}); err != nil {
		return err
	}
	countWritten([]prepared{p})
	return nil
}

// prepared is one audit entry with everything computed that does not depend on the chain head (Q1: done before the
// head lock is taken).
type prepared struct {
	ctx       context.Context
	plugin    string
	row       store.AppendChainedEventParams
	sanitized map[string]any
	forward   map[string]any // core.audit.recorded payload; nil when the entry is not forwarded from here
}

// prepare validates e and builds its row: actor, scope, redaction, canonical changes, PII digest. For a core entry it
// also builds the core.audit.recorded payload that appendPrepared publishes.
func (s *Service) prepare(ctx context.Context, e module.AuditEntry, plugin string) (prepared, error) {
	if e.Action == "" {
		return prepared{}, errors.New("audit action is required")
	}
	if len(s.hmacKey()) == 0 {
		return prepared{}, ErrNoHMACKey
	}
	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	now := s.now().Truncate(time.Microsecond)

	actorType := "system"
	var actorID *uuid.UUID
	var sessHash []byte
	var ip, reqID string
	a, ok := module.ActorFrom(ctx)
	if plugin != "" { // P7: a plugin entry records the actor the core authenticated, never one the plugin put in ctx
		a, ok = actorctx.From(ctx)
	}
	if ok {
		if a.SubjectType != "" {
			actorType = a.SubjectType
		} else {
			actorType = "user"
		}
		if a.ID != uuid.Nil {
			cid := a.ID
			actorID = &cid
		}
		if a.SessionID != uuid.Nil {
			sum := sha256.Sum256(a.SessionID[:])
			sessHash = sum[:]
		}
		ip = a.IP
		reqID = a.RequestID
	}
	if reqID == "" {
		reqID = apierr.RequestID(ctx)
	}
	ua, _ := ctx.Value(uaKey).(string)

	var actorName, actorEmail string
	if info, ok := ctx.Value(actorInfoKey).(actorInfo); ok {
		actorName, actorEmail = info.Name, info.Email
	} else if actorID != nil && s.Users != nil {
		if u, err := s.Users.Get(ctx, *actorID); err == nil && u != nil {
			actorName, actorEmail = u.Name, u.Email
		}
	}

	res := e.Result
	if res == "" {
		res = ResultSuccess
	}

	var mod string
	{
		s.mu.RLock()
		mod = s.actionModules[e.Action]
		s.mu.RUnlock()
		if mod == "" {
			if prefix, _, ok := strings.Cut(e.Action, "."); ok {
				mod = prefix
			}
		}
	}

	var targetID *uuid.UUID
	if e.TargetID != uuid.Nil {
		tid := e.TargetID
		targetID = &tid
	}

	var scopeMod, scopeKind *string
	var scopeID *uuid.UUID
	if sc, ok := ctx.Value(scopeKey).(*module.ScopeRef); ok && sc != nil {
		m, k, sid := sc.Module, sc.Kind, sc.ID
		scopeMod, scopeKind, scopeID = &m, &k, &sid
	}
	if e.Scope != nil {
		m, k, sid := e.Scope.Module, e.Scope.Kind, e.Scope.ID
		scopeMod, scopeKind, scopeID = &m, &k, &sid
	}

	var batchID *uuid.UUID
	if bid, ok := auditport.BatchID(ctx); ok && bid != uuid.Nil {
		b := bid
		batchID = &b
	}
	if e.BatchID != uuid.Nil {
		b := e.BatchID
		batchID = &b
	}

	if plugin != "" {
		mod = plugin
		e.Fields = s.pluginFields(e)
	}
	sanitized := s.redact(e) // AUD-04/SEC-11: allowlist of the action, then the denylist
	changesJSON, err := CanonicalJSON(sanitized)
	if err != nil {
		return prepared{}, err
	}

	piiDigest := ComputePIIDigest(s.hmacKey(), ip, ua, actorName, actorEmail)

	row := store.AppendChainedEventParams{
		ID: id, OccurredAt: now, ActorType: actorType, ActorID: actorID, SessionIDHash: sessHash,
		Action: e.Action, Module: mod, TargetType: e.TargetType, TargetID: targetID,
		ScopeModule: scopeMod, ScopeKind: scopeKind, ScopeID: scopeID, Result: res, Changes: changesJSON,
		Reason: e.Reason, BatchID: batchID, RequestID: reqID, PiiDigest: piiDigest,
		Ip: ip, UserAgent: ua, ActorName: actorName, ActorEmail: actorEmail,
	}
	p := prepared{ctx: ctx, plugin: plugin, row: row, sanitized: sanitized}
	if plugin == "" && s.ForwardEvents && s.Events != nil && e.Action != "audit.forward" {
		p.forward = map[string]any{"id": id, "action": e.Action, "occurred_at": now, "result": res}
	}
	return p, nil
}

// appendPrepared writes prepared entries in order. Plugin entries go through core_api one by one (it locks the head
// itself). With tamper evidence, the core entries lock the chain head (FOR UPDATE on its single row) once, are hashed
// in Go and appended in one statement (one entry) or one pgx batch (several): the lock is held for those two round
// trips plus the rest of the caller's transaction (S1, Q1). It updates no metric: its callers count what they wrote
// (countWritten, drainOnce).
func (s *Service) appendPrepared(ctx context.Context, tx pgx.Tx, items []prepared) error {
	s.publishRecorded(ctx, tx, items) // outbox inserts, before the head is locked
	q := store.New(tx)
	var core []prepared
	for _, it := range items {
		if it.plugin != "" {
			if err := s.appendPlugin(it.ctx, tx, it.plugin, it.row); err != nil {
				return err
			}
			continue
		}
		core = append(core, it)
	}
	if len(core) == 0 {
		return nil
	}
	if !s.TamperEvidence {
		for _, it := range core {
			r := it.row
			if _, err := q.InsertPlainEvent(ctx, store.InsertPlainEventParams{
				ID: r.ID, OccurredAt: r.OccurredAt, ActorType: r.ActorType, ActorID: r.ActorID, SessionIDHash: r.SessionIDHash,
				Action: r.Action, Module: r.Module, TargetType: r.TargetType, TargetID: r.TargetID,
				ScopeModule: r.ScopeModule, ScopeKind: r.ScopeKind, ScopeID: r.ScopeID, Result: r.Result, Changes: r.Changes,
				Reason: r.Reason, BatchID: r.BatchID, RequestID: r.RequestID, PiiDigest: r.PiiDigest,
			}); err != nil {
				return fmt.Errorf("insert audit_events: %w", err)
			}
			if err := q.InsertPII(ctx, store.InsertPIIParams{AuditEventID: r.ID, OccurredAt: r.OccurredAt, Ip: r.Ip, UserAgent: r.UserAgent, ActorName: r.ActorName, ActorEmail: r.ActorEmail}); err != nil {
				return fmt.Errorf("insert audit_pii: %w", err)
			}
		}
		return nil
	}
	head, err := q.LockChainHead(ctx)
	if err != nil {
		return fmt.Errorf("lock audit chain head: %w", err)
	}
	seq, prev := head.LastSeq, head.LastHash
	rows := make([]store.AppendChainedEventParams, len(core))
	for i, it := range core {
		r := it.row
		seq++
		r.Seq, r.PrevHash = seq, prev
		r.EventHash = ComputeEventHashV2(s.hmacKey(), EventHashInput{
			PrevHash: prev, Seq: seq, OccurredAt: r.OccurredAt, ActorType: r.ActorType, ActorID: r.ActorID, SessionIDHash: r.SessionIDHash,
			Action: r.Action, Module: r.Module, TargetType: r.TargetType, TargetID: r.TargetID,
			ScopeModule: r.ScopeModule, ScopeKind: r.ScopeKind, ScopeID: r.ScopeID, Result: r.Result, CanonicalChanges: r.Changes,
			Reason: r.Reason, BatchID: r.BatchID, RequestID: r.RequestID, PIIDigest: r.PiiDigest,
		})
		prev = r.EventHash
		rows[i] = r
	}
	if len(rows) == 1 {
		if err := q.AppendChainedEvent(ctx, rows[0]); err != nil {
			return fmt.Errorf("insert audit_events: %w", err)
		}
		return nil
	}
	batch := make([]store.AppendChainedEventBatchParams, len(rows))
	for i, r := range rows {
		batch[i] = store.AppendChainedEventBatchParams(r)
	}
	var berr error
	br := q.AppendChainedEventBatch(ctx, batch)
	br.Exec(func(_ int, err error) {
		if err != nil && berr == nil {
			berr = err
		}
	})
	if err := br.Close(); err != nil && berr == nil {
		berr = err
	}
	if berr != nil {
		return fmt.Errorf("insert audit_events: %w", berr)
	}
	return nil
}

// countWritten updates the audit metrics for entries written in the caller's transaction. A core entry counts in
// webkit_audit_events_total here: the caller commits, and nothing tells this package when (a rolled-back write may
// have been counted). A plugin entry is only queued here; it counts once the drain that chains it has committed
// (drainOnce), so it is not counted twice. Security events are counted here for both (countSecurityEvent).
func countWritten(items []prepared) {
	for _, it := range items {
		if it.plugin == "" {
			metrics.AuditEvents.WithLabelValues(it.row.Result).Inc()
		}
		countSecurityEvent(it.row.Action, it.row.Result, it.sanitized)
	}
}

// pluginFields is the allowlist of a plugin entry: the fields declared with the action (AuditAction.WithFields),
// narrowed by AuditEntry.Fields; nil (unregistered default rules) when the action declared none.
func (s *Service) pluginFields(e module.AuditEntry) []string {
	s.mu.RLock()
	declared, ok := s.actionFields[e.Action]
	s.mu.RUnlock()
	if !ok {
		return nil
	}
	if e.Fields == nil {
		return declared
	}
	out := []string{}
	for _, f := range e.Fields {
		if slices.Contains(declared, f) {
			out = append(out, f)
		}
	}
	return out
}

// appendPlugin queues r through core_api.audit_append in the plugin's transaction (P2, P7). The plugin never locks
// the chain head: the core chains the entry later on its own pool (DrainPlugin), after checking the entry MAC
// computed here with a key derived from the audit HMAC key, which never leaves this service. It notes the entry
// (auditport.NoteQueued) here, where it is queued, whether it comes from InTxPlugin or from a batch's WriteDeferred.
func (s *Service) appendPlugin(ctx context.Context, tx pgx.Tx, plugin string, r store.AppendChainedEventParams) error {
	forward := s.ForwardEvents && r.Action != "audit.forward"
	r.Module = plugin
	mac, err := pluginEntryMAC(s.hmacKey(), r, forward)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,
		$19,$20,$21,$22,$23)`,
		r.ID, r.OccurredAt, r.ActorType, r.ActorID, r.SessionIDHash, r.Action, r.TargetType, r.TargetID,
		r.ScopeModule, r.ScopeKind, r.ScopeID, r.Result, string(r.Changes), r.Reason, r.BatchID, r.RequestID, r.PiiDigest,
		r.Ip, r.UserAgent, r.ActorName, r.ActorEmail, forward, mac); err != nil {
		return fmt.Errorf("core_api.audit_append: %w", err)
	}
	auditport.NoteQueued(tx) // the host transaction (plugins.Manager.DrainingTx) chains it after the commit
	return nil
}

// publishRecorded queues core.audit.recorded for the forwarded entries of items. A failure does not fail the write:
// the audit rows and their chain links must commit. All publishes share one savepoint (a savepoint per entry would
// overflow PostgreSQL's 64 subtransaction cache in a full batch), so one SQL error drops the events of all items.
func (s *Service) publishRecorded(ctx context.Context, tx pgx.Tx, items []prepared) {
	var events []map[string]any
	for _, it := range items {
		if it.forward != nil {
			events = append(events, it.forward)
		}
	}
	if len(events) == 0 {
		return
	}
	besteffort.Tx(wklog.WithLogger(ctx, s.Log), besteffort.OpAuditPublish, tx, func(sp pgx.Tx) error {
		for _, ev := range events {
			if err := s.Events.Publish(ctx, sp, "core.audit.recorded", ev); err != nil {
				return err
			}
		}
		return nil
	}, "records", len(events))
}

// VerifyChain validates the hash chain and pii_digest consistency (AUD-07).
// A pii_digest mismatch is accepted ONLY when audit_pii.anonymized_at IS NOT NULL
// and a corresponding privacy.anonymize event exists for that user in the chain.
// Runs in a REPEATABLE READ read-only transaction so live writes during pagination
// cannot cause false-positive chain_head_mismatch errors.
func (s *Service) VerifyChain(ctx context.Context) (*VerifyResult, error) {
	return s.VerifyChainWith(ctx, VerifyOptions{})
}

// VerifyChainWith is VerifyChain with external anchors, a bound on the reported mismatches and retention awareness
// (the `audit-verify` command). It only reads.
func (s *Service) VerifyChainWith(ctx context.Context, opts VerifyOptions) (*VerifyResult, error) {
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = tx.Rollback(rctx)
		cancel()
	}()
	// The check reads the whole chain: db.statement_timeout (10s, for requests) and a server-wide idle-in-transaction
	// timeout must not cut it short. SET LOCAL also holds behind a transaction pooler.
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = 0; SET LOCAL idle_in_transaction_session_timeout = 0`); err != nil {
		return nil, err
	}
	q := store.New(tx)
	retentionMonths := opts.RetentionMonths
	if retentionMonths > 0 {
		if m, ok := RetentionMonthsSetting(ctx, tx); ok {
			retentionMonths = m
		}
	}
	anon, err := q.AnonymizedUsers(ctx)
	if err != nil {
		return nil, err
	}
	anonymizedUsers := map[uuid.UUID]bool{}
	for _, id := range anon {
		if id != nil {
			anonymizedUsers[*id] = true
		}
	}
	epoch, err := q.GetHMACEpoch(ctx)
	if err != nil {
		return nil, err
	}
	head, err := q.GetChainHead(ctx)
	if err != nil {
		return nil, err
	}

	res := &VerifyResult{Valid: true, HeadSeq: head.LastSeq, HeadHash: hex.EncodeToString(head.LastHash), limit: opts.MaxMismatches}
	now := s.now()
	var expectedPrev []byte
	var lastID uuid.UUID
	var firstSeq, lastSeq int64
	var lastHash []byte
	var lastAt, oldest time.Time
	// Holes that may be retention's, by month boundary; decided once the oldest remaining row is known.
	type hole struct {
		n     int
		first []VerifyMismatch
	}
	holes := map[time.Time]*hole{}
	anchorStatus := make([]string, len(opts.Anchors))
	anchorHole := map[int]time.Time{}
	// S1: keyset pages of verifyPageSize rows (by seq), O(page) memory instead of loading the whole history.
	var after int64
	for {
		page, err := q.ChainForVerifyPage(ctx, store.ChainForVerifyPageParams{AfterSeq: after, PageSize: int32(verifyPageSize)})
		if err != nil {
			return nil, err
		}
		for _, r := range page {
			if res.Checked > 0 && !bytes.Equal(r.PrevHash, expectedPrev) {
				m := VerifyMismatch{Seq: r.Seq, EventID: r.ID, Reason: "prev_hash_mismatch"}
				b := monthStart(lastAt)
				if retentionMonths > 0 && r.Seq > lastSeq+1 && lastAt.Sub(b) < retentionSlack && r.OccurredAt.Sub(b) < retentionSlack && !b.After(now.AddDate(0, -1, 0)) {
					h := holes[b]
					if h == nil {
						h = &hole{}
						holes[b] = h
					}
					h.n++
					if opts.MaxMismatches <= 0 || len(h.first) < opts.MaxMismatches {
						h.first = append(h.first, m)
					}
					for i, a := range opts.Anchors {
						if a.Seq > lastSeq && a.Seq < r.Seq {
							anchorHole[i] = b
						}
					}
				} else {
					res.fail(m)
				}
			}
			if res.Checked == 0 {
				firstSeq, oldest = r.Seq, r.OccurredAt
			} else if r.OccurredAt.Before(oldest) {
				oldest = r.OccurredAt
			}
			for i, a := range opts.Anchors {
				if a.Seq != r.Seq {
					continue
				}
				if bytes.Equal(a.Hash, r.EventHash) && anchorStatus[i] != AnchorMismatch {
					anchorStatus[i] = AnchorOK
				} else {
					anchorStatus[i] = AnchorMismatch
				}
			}
			res.Checked++
			s.verifyRow(r, epoch, anonymizedUsers, res)
			expectedPrev = r.EventHash
			lastID, lastSeq, lastHash, lastAt = r.ID, r.Seq, r.EventHash, r.OccurredAt
		}
		if len(page) < verifyPageSize {
			break
		}
		after = page[len(page)-1].Seq
	}
	// Retention removes whole months from the oldest end: only a hole at the boundary where the remaining rows start
	// can be its doing.
	boundary := monthStart(oldest)
	for b, h := range holes {
		if b.Equal(boundary) {
			res.RetentionGaps += h.n
			continue
		}
		for _, m := range h.first {
			res.fail(m)
		}
		res.MismatchCount += h.n - len(h.first)
	}
	// Chain head: the last row must be exactly what the head says. A deleted tail leaves head ahead of the rows; a
	// forged tail leaves the head behind or different.
	if res.Checked > 0 {
		if lastSeq != head.LastSeq || !bytes.Equal(lastHash, head.LastHash) {
			res.fail(VerifyMismatch{Seq: head.LastSeq, EventID: lastID, Reason: "chain_head_mismatch"})
		}
	} else if head.LastSeq != 0 {
		res.fail(VerifyMismatch{Seq: head.LastSeq, Reason: "chain_head_mismatch"})
	}
	// An anchored row that is gone counts as retired only when it lies before the remaining rows (or in an accepted
	// hole) and those reach back past the retention period: deleting up to a recent anchor does not pass as that.
	expired := retentionMonths > 0 && res.Checked > 0 && !boundary.After(now.AddDate(0, -retentionMonths, 0))
	for i, a := range opts.Anchors {
		status := anchorStatus[i]
		b, inHole := anchorHole[i]
		switch {
		case head.LastSeq < a.Seq:
			status = AnchorHeadBehind
		case status != "":
		case expired && (a.Seq < firstSeq || inHole && b.Equal(boundary)):
			status = AnchorRetired
		default:
			status = AnchorRowMissing
		}
		res.Anchors = append(res.Anchors, AnchorResult{Seq: a.Seq, Status: status})
		if status != AnchorOK && status != AnchorRetired {
			res.fail(VerifyMismatch{Seq: a.Seq, Reason: "anchor_" + status})
		}
	}
	return res, nil
}

var verifyPageSize = 2000

// verifyKeys are the keys a stored row may have been hashed with: the current one, then the retired ones.
func (s *Service) verifyKeys() [][]byte {
	keys := make([][]byte, 0, 1+len(s.PrevHMACKeys))
	if k := s.hmacKey(); len(k) > 0 {
		keys = append(keys, k)
	}
	for _, k := range s.PrevHMACKeys {
		if len(k) > 0 {
			keys = append(keys, k)
		}
	}
	return keys
}

func (s *Service) verifyRow(r store.ChainForVerifyPageRow, epoch int64, anonymizedUsers map[uuid.UUID]bool, res *VerifyResult) {
	// Changes that cannot be decoded cannot be checked against the hash: they are a mismatch. A row is hashed over the
	// canonical form of its changes or, written before the canonical number form, over the exact legacy one
	// (legacyChanges), tried only when the canonical one fails.
	keys := s.verifyKeys()
	matches := func(changes []byte) bool {
		if r.Seq < epoch { // unkeyed hash of the rows before the keyed one; the epoch is fixed by migration
			return bytes.Equal(ComputeEventHash(r.PrevHash, r.Seq, r.OccurredAt, r.ActorType, r.ActorID, r.Action, r.TargetType,
				r.TargetID, r.Result, changes, r.PiiDigest), r.EventHash)
		}
		in := EventHashInput{
			PrevHash: r.PrevHash, Seq: r.Seq, OccurredAt: r.OccurredAt, ActorType: r.ActorType, ActorID: r.ActorID,
			SessionIDHash: r.SessionIDHash, Action: r.Action, Module: r.Module, TargetType: r.TargetType, TargetID: r.TargetID,
			ScopeModule: r.ScopeModule, ScopeKind: r.ScopeKind, ScopeID: r.ScopeID, Result: r.Result, CanonicalChanges: changes,
			Reason: r.Reason, BatchID: r.BatchID, RequestID: r.RequestID, PIIDigest: r.PiiDigest,
		}
		for _, k := range keys {
			if bytes.Equal(ComputeEventHashV2(k, in), r.EventHash) {
				return true
			}
		}
		return false
	}
	canon, readable := canonicalChanges(r.Changes)
	hashMatched := readable && matches(canon)
	if readable && !hashMatched {
		if legacy, ok := legacyChanges(r.Changes, canon); ok {
			hashMatched = matches(legacy)
		}
	}
	if !hashMatched || !readable {
		res.fail(VerifyMismatch{Seq: r.Seq, EventID: r.ID, Reason: "event_hash_mismatch"})
	}
	piiMatched := false
	for _, k := range keys {
		if bytes.Equal(ComputePIIDigest(k, r.Ip, r.UserAgent, r.ActorName, r.ActorEmail), r.PiiDigest) {
			piiMatched = true
			break
		}
	}
	if !piiMatched {
		if r.AnonymizedAt != nil && r.ActorID != nil && anonymizedUsers[*r.ActorID] {
			res.AcceptedAnonymized++
		} else {
			res.fail(VerifyMismatch{Seq: r.Seq, EventID: r.ID, Reason: "pii_digest_mismatch"})
		}
	}
}

var (
	_ auditport.OutcomeRecorder = (*Service)(nil)
	_ auditport.DeniedRecorder  = (*Service)(nil)
	_ auditport.DeferredWriter  = (*Service)(nil)
)

// RecordOutcome writes one audit entry in its own transaction for events that have no business tx to join:
// failed logins, failed MFA, permission denials (AUD-02). result is ResultFailure or ResultDenied.
// Errors are returned but callers on a failure path should ignore them (never mask the original error).
func (s *Service) RecordOutcome(ctx context.Context, result string, e module.AuditEntry) error {
	e.Result = result
	if result == ResultDenied {
		// Marked before the write: a failed write is not retried by the router; the caller's besteffort metric is the
		// signal.
		apierr.MarkDeniedAudited(ctx) // the router does not record this refusal again (AUD-02, M1 gap #1)
	}
	run := func(tx pgx.Tx) error { return s.InTx(ctx, tx, e) }
	if s.Tx != nil {
		return s.Tx.WithTx(ctx, run)
	}
	if s.DB == nil {
		return errors.New("audit: no database")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after commit
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RecordDenied records a permission_denied outcome (action authz.permission_denied) for the actor in ctx.
func (s *Service) RecordDenied(ctx context.Context, perm string, scope *module.ScopeRef) error {
	return s.RecordOutcome(ctx, ResultDenied, module.AuditEntry{
		Action: "authz.permission_denied", Scope: scope, Changes: map[string]any{"permission": perm},
	})
}

// Middleware puts the request User-Agent into ctx so every audit entry records it (AUD-03).
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithUserAgent(r.Context(), r.UserAgent())))
	})
}

// Module is the core audit component.
type Module struct {
	module.Base
	svc *Service
}

func New() *Module {
	return &Module{svc: &Service{TamperEvidence: true, actionModules: map[string]string{}}}
}

func Component() module.Module { return New() }

func (m *Module) Name() string      { return "audit" }
func (m *Module) IsCore()           {}
func (m *Module) Service() *Service { return m.svc }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{
			Code:         "audit:read",
			Description:  module.I18n{"vi": "Xem nhật ký audit", "en": "Read audit logs"},
			GlobalOnly:   false,
			DefaultRoles: []string{"owner", "auditor"}, // spec matrix RBAC-03
		},
		{
			Code:         "audit:export",
			Description:  module.I18n{"vi": "Xuất nhật ký audit", "en": "Export audit logs"},
			GlobalOnly:   false,
			DefaultRoles: []string{"auditor"},
		},
	}
}

func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		{Code: "security.bulk_read", Label: module.I18n{"vi": "Đọc hàng loạt vượt 20.000 bản ghi/giờ", "en": "Bulk read over 20,000 records/hour"}},
		{Code: "audit.export", Label: module.I18n{"vi": "Xuất nhật ký audit", "en": "Export audit logs"}},
		{Code: "authz.permission_denied", Label: module.I18n{"vi": "Bị từ chối quyền", "en": "Permission denied"}},
	}
}

func (m *Module) Extensions() module.Extensions {
	return module.Extensions{
		ExportKinds: []module.ExportKind{&auditExportKind{svc: m.svc}},
		SavedFilters: []module.SavedFilterTarget{
			{Code: "audit_events", Label: module.I18n{"vi": "Nhật ký audit", "en": "Audit events"}, Permission: "audit:read"},
		},
	}
}

func (m *Module) Provide(d *module.Deps) error {
	d.Audit = m.svc
	return nil
}

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	m.svc.actions = nil
	m.svc.actionModules = map[string]string{}
	m.svc.actionFields = map[string][]string{}
	for _, mod := range r.Modules {
		for _, a := range mod.AuditActions() {
			m.svc.actions = append(m.svc.actions, ActionCatalogItem{Code: a.Code, Label: a.Label, Module: mod.Name()})
			m.svc.actionModules[a.Code] = mod.Name()
			if a.Fields != nil {
				m.svc.actionFields[a.Code] = a.Fields
			}
		}
	}
	// settings.update records the registered setting keys only (their values are schema-validated objects).
	if _, ok := m.svc.actionFields["settings.update"]; !ok {
		keys := make([]string, 0, len(r.Settings))
		for _, sd := range r.Settings {
			keys = append(keys, sd.Key)
		}
		m.svc.actionFields["settings.update"] = keys
	}
	m.svc.scopeProviders = nil
	for _, ext := range r.Extensions {
		for _, sp := range ext.Scope {
			m.svc.scopeProviders = append(m.svc.scopeProviders, scopeKeyRef{Module: ext.Module, Kind: sp.Kind()})
		}
	}
	return nil
}

func (m *Module) Init(ctx context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Authz = d.Authz
	m.svc.Users = d.Users
	m.svc.Events = d.Events
	m.svc.Log = d.Log
	m.svc.Clock = d.Clock
	var cfgKey string
	if d.Config != nil {
		m.svc.TamperEvidence = d.Config.Bool("tamper_evidence", true)
		m.svc.ForwardEvents = d.Config.Bool("forward", false)
		cfgKey = d.Config.String("hmac_key", "")
	}
	if root := config.RootOf(d.Config); root.Loaded() {
		// A loaded config holds "none" for an absent key, so anything else here (an empty value too) is refused, never
		// guessed: Validate reports it first, this covers a Build without Validate.
		switch root.Audit.TamperEvidence {
		case "hash_chain":
			m.svc.TamperEvidence = true
		case "none":
			m.svc.TamperEvidence = false
		default:
			return fmt.Errorf("audit.tamper_evidence: must be one of none, hash_chain, got %q", root.Audit.TamperEvidence)
		}
		m.svc.ForwardEvents = root.Audit.Forward != ""
		if cfgKey == "" {
			cfgKey = root.Keys.AuditHMAC
		}
		// AUD-05: the forwarder of core.audit.recorded to audit.forward (stdout or http(s)).
		fc, err := ForwardConfigFrom(root)
		if err != nil {
			return err
		}
		if d.DB != nil {
			f, err := NewForwarder(fc, d.DB)
			if err != nil {
				return err
			}
			m.svc.SetForwarder(f)
		}
		if b, ok := d.Events.(interface {
			SetBatchHandler(string, int, int, func(context.Context, []module.Event) error)
		}); ok {
			b.SetBatchHandler(ForwardSubscription, fc.BatchSize, fc.MaxAttempts, m.svc.handleForward)
		}
	}
	if d.DB != nil {
		metrics.SetAuditOutboxSource(m.svc.forwardStats)
	}
	// B1: production is decided by the loaded config (app.deploy_env, normalized), not by reading the env var here.
	// Without a config (bare test app) deployEnv stays "" and counts as production (fail closed).
	var deployEnv string
	if root := config.RootOf(d.Config); root != nil {
		deployEnv = root.App.DeployEnv
	}
	key, err := ResolveHMACKey(os.Getenv("WEBKIT_KEYS_AUDIT_HMAC"), cfgKey, deployEnv, m.svc.TamperEvidence)
	if err != nil {
		return err
	}
	m.svc.HMACKey = key
	m.svc.PrevHMACKeys = nil
	for _, v := range strings.Split(os.Getenv("WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS"), ",") {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		k, err := ResolveHMACKey(v, "", deployEnv, false)
		if err != nil {
			return fmt.Errorf("WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS: %w", err)
		}
		m.svc.PrevHMACKeys = append(m.svc.PrevHMACKeys, k)
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	// audit:read system-wide or at any scope at the router; handlers narrow to the scopes held (AUD-06).
	p := []module.RouteOption{module.Require("audit:read"), module.AnyScope(module.AnyScopeAll)}
	r.GET("/audit-events", m.handleList, p...)
	r.GET("/audit-events/{audit_event_id}", m.handleGet, p...)
	r.GET("/audit-actions", m.handleActions, p...)
	// GET /{resource}/{id}/history for core resources with a detail page (spec 8.7).
	r.GET("/users/{user_id}/history", m.svc.HistoryHandler("user", "user_id", ""), module.Require("user:manage"))
	// Group and role history (M4): audit:read or the managing permission, system-wide. The handler re-checks and
	// masks IP, user agent, name and email unless the caller holds audit:read.
	r.GET("/groups/{group_id}/history", m.svc.HistoryHandler("group", "group_id", "group:manage"), module.Require("audit:read", "group:manage"), module.AnyScope(module.AnyScopeAll))
	r.GET("/roles/{role_id}/history", m.svc.HistoryHandler("role", "role_id", "role:manage"), module.Require("audit:read", "role:manage"), module.AnyScope(module.AnyScopeAll))
	r.GET("/service-accounts/{service_account_id}/history", m.svc.HistoryHandler("service_account", "service_account_id", ""), module.Require("member:manage"))
}

// HistoryHandler returns a reusable handler for GET /{resource}/{id}/history (spec 8.7).
func (s *Service) HistoryHandler(targetType, idParam, perm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handleHistory(s, targetType, idParam, perm, w, r)
	}
}

// RetentionMonthsSetting reads the months of audit retention from the core.audit setting (core.audit.retention_months).
// It reports false when no override is stored or the stored value is unusable, so the caller falls back to config.
func RetentionMonthsSetting(ctx context.Context, db store.DBTX) (int, bool) {
	raw, err := store.New(db).GetAuditSetting(ctx)
	if err != nil {
		return 0, false
	}
	var v struct {
		RetentionMonths int `json:"retention_months"`
	}
	if json.Unmarshal(raw, &v) != nil || v.RetentionMonths <= 0 {
		return 0, false
	}
	return v.RetentionMonths, true
}

// MarshalJSON renders the spec AuditEvent: nested actor/target/scope, changes as [{field, before, after}].
func (e Event) MarshalJSON() ([]byte, error) {
	a := coreapi.AuditEvent{
		Id: e.ID, Seq: &e.Seq, OccurredAt: e.OccurredAt, Action: e.Action, Module: e.Module, Result: coreapi.AuditEventResult(e.Result),
		RequestId: e.RequestID, Ip: e.IP, UserAgent: e.UserAgent, BatchId: e.BatchID, AnonymizedAt: e.AnonymizedAt,
	}
	a.Actor = coreapi.AuditActor{Type: coreapi.AuditActorType(e.ActorType), Id: e.ActorID, Name: e.ActorName}
	if e.ActorEmail != "" {
		a.Actor.Email = &e.ActorEmail
	}
	if e.Reason != "" {
		a.Reason = &e.Reason
	}
	if e.TargetID != nil {
		name := e.TargetName
		if name == "" {
			name = e.TargetID.String()
		}
		a.Target = &coreapi.AuditTarget{Type: e.TargetType, Id: *e.TargetID, Name: name}
	}
	if e.ScopeID != nil {
		a.Scope = &coreapi.ScopeRef{Module: e.ScopeModule, Type: e.ScopeKind, Id: e.ScopeID.String(), Name: e.ScopeID.String()}
	}
	if len(e.Changes) > 0 {
		keys := make([]string, 0, len(e.Changes))
		for k := range e.Changes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		cs := make([]coreapi.AuditChange, 0, len(keys))
		for _, k := range keys {
			c := coreapi.AuditChange{Field: k}
			if m, ok := e.Changes[k].(map[string]any); ok && (m["before"] != nil || m["after"] != nil) {
				c.Before, c.After = m["before"], m["after"]
			} else {
				c.After = e.Changes[k]
			}
			cs = append(cs, c)
		}
		a.Changes = &cs
	}
	return json.Marshal(a)
}

// UnmarshalJSON reads what MarshalJSON writes.
func (e *Event) UnmarshalJSON(b []byte) error {
	var a coreapi.AuditEvent
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*e = Event{
		ID: a.Id, OccurredAt: a.OccurredAt, ActorType: string(a.Actor.Type), ActorID: a.Actor.Id, ActorName: a.Actor.Name,
		Action: a.Action, Module: a.Module, Result: string(a.Result), BatchID: a.BatchId, RequestID: a.RequestId,
		IP: a.Ip, UserAgent: a.UserAgent, AnonymizedAt: a.AnonymizedAt,
	}
	if a.Actor.Email != nil {
		e.ActorEmail = *a.Actor.Email
	}
	if a.Seq != nil {
		e.Seq = *a.Seq
	}
	if a.Reason != nil {
		e.Reason = *a.Reason
	}
	if a.Target != nil {
		id := a.Target.Id
		e.TargetType, e.TargetID = a.Target.Type, &id
	}
	if a.Scope != nil {
		e.ScopeModule, e.ScopeKind = a.Scope.Module, a.Scope.Type
		if id, err := uuid.Parse(a.Scope.Id); err == nil {
			e.ScopeID = &id
		}
	}
	if a.Changes != nil {
		e.Changes = map[string]any{}
		for _, c := range *a.Changes {
			e.Changes[c.Field] = c.After
		}
	}
	return nil
}
