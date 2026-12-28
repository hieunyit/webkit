package audit

// Verification of the hash chain (AUD-07): VerifyChain and the check behind the `audit-verify` command. Its queries
// are hand-written here, not in the sqlc store: the chain is read as one streamed result, which sqlc (:many collects
// every row) cannot express.

import (
	"bytes"
	"context"
	"encoding/hex"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
)

type VerifyMismatch struct {
	Seq int64 `json:"seq"`
	// PrevSeq is the sequence number of the row before, set for prev_hash_mismatch and seq_gap.
	PrevSeq int64     `json:"prev_seq,omitempty"`
	EventID uuid.UUID `json:"event_id"`
	Reason  string    `json:"reason"`
}

// ChainGap is a hole in the chain: the sequence numbers on both sides and how many are missing between them.
type ChainGap struct {
	PrevSeq int64 `json:"prev_seq"`
	NextSeq int64 `json:"next_seq"`
	Missing int64 `json:"missing"`
}

type VerifyResult struct {
	Checked            int              `json:"checked"`
	Valid              bool             `json:"valid"` // no mismatch; the command also weighs the fields below
	AcceptedAnonymized int              `json:"accepted_anonymized"`
	Mismatches         []VerifyMismatch `json:"mismatches,omitempty"`
	// HeadSeq / HeadHash are the chain head recorded in the database; publish them to an external anchor (SIEM,
	// object lock) so a later rewrite of both the tail and the head table is still detectable (AUD-07, SECREV M5).
	HeadSeq  int64  `json:"head_seq"`
	HeadHash string `json:"head_hash,omitempty"`
	// MismatchCount counts every mismatch, including those VerifyOptions.MaxMismatches left out of Mismatches.
	MismatchCount int `json:"mismatch_count,omitempty"`
	// RetentionGaps counts the holes in the chain accepted as left by partition retention (VerifyOptions); Gaps lists
	// them.
	RetentionGaps int            `json:"retention_gaps,omitempty"`
	Gaps          []ChainGap     `json:"gaps,omitempty"`
	Anchors       []AnchorResult `json:"anchors,omitempty"`

	// UnexplainedGaps are holes in the oldest, already expired month that do not have both sides within
	// retentionSlack of its start: retention can leave them, but that cannot be shown.
	UnexplainedGaps []ChainGap `json:"unexplained_gaps,omitempty"`
	// PrefixMissing: the oldest chained events are gone and what remains is too young for retention to explain it.
	PrefixMissing bool `json:"prefix_missing,omitempty"`
	// PrefixAccepted: the same, but accepted on VerifyOptions.ConfirmedFirstSeq.
	PrefixAccepted bool `json:"prefix_accepted,omitempty"`
	// AcceptedGaps are the holes accepted on VerifyOptions.AcceptedGaps.
	AcceptedGaps     []ChainGap `json:"accepted_gaps,omitempty"`
	FirstSeq         int64      `json:"first_seq,omitempty"`
	OldestOccurredAt *time.Time `json:"oldest_occurred_at,omitempty"`
	// RetentionMonths is the retention the check used and RetentionSource where it came from: "config" or "setting".
	RetentionMonths int    `json:"retention_months,omitempty"`
	RetentionSource string `json:"retention_source,omitempty"`
	// HMACFromSeq is core.audit_hash_epoch: rows below it are accepted by the unkeyed hash; LegacyUnkeyed counts them.
	HMACFromSeq   int64 `json:"hmac_from_seq"`
	LegacyUnkeyed int   `json:"legacy_unkeyed"`
	// PIIRemovedByRetention counts rows without audit_pii in a month past retention (`partitions` deletes the PII of a
	// month before it detaches the partition).
	PIIRemovedByRetention int `json:"pii_removed_by_retention,omitempty"`
	// AcceptedAnonymizedUnchained is the part of AcceptedAnonymized whose only privacy.anonymize marker is not chained.
	AcceptedAnonymizedUnchained int `json:"accepted_anonymized_unchained,omitempty"`
	// UnchainedAfterStart counts the events without event_hash that occurred after the oldest-numbered chained event.
	UnchainedAfterStart int64      `json:"unchained_after_start,omitempty"`
	UnchainedNewest     *time.Time `json:"unchained_newest,omitempty"`
	// UnchainedTotal counts every event without event_hash, older than the chain too: none of them is verified, and
	// their occurred_at proves nothing.
	UnchainedTotal int64 `json:"unchained_total,omitempty"`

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

// Anchor statuses. AnchorRetired and AnchorUnexplained are not mismatches, but that anchor proves nothing any more.
const (
	AnchorOK          = "ok"
	AnchorMismatch    = "mismatch"        // the row with that seq has another hash
	AnchorHeadBehind  = "head_behind"     // the chain head is below the anchor
	AnchorRowMissing  = "row_missing"     // the row is gone and retention does not explain it
	AnchorRetired     = "retired"         // the row is gone where partition retention removes rows
	AnchorUnexplained = "unexplained_gap" // the row is in one of VerifyResult.UnexplainedGaps
)

type AnchorResult struct {
	Seq    int64  `json:"seq"`
	Status string `json:"status"`
}

// VerifyOptions tunes VerifyChainWith; the zero value is VerifyChain.
type VerifyOptions struct {
	MaxMismatches int // mismatches kept in the result; 0 = all
	Anchors       []Anchor
	// RetentionMonths > 0 (the audit.retention_months of the config) makes the check aware of partition retention. The
	// larger of it and the core.audit.retention_months setting is used: the app login can write the setting, and a
	// short one would pass off a deletion as retention. With 0, every hole and every missing audit_pii row is a
	// mismatch and no anchor is retired.
	RetentionMonths int
	// LegacyBefore > 0 is a sequence number the operator confirmed from outside the database: rows below it may carry
	// the unkeyed hash. An epoch above it is a mismatch.
	LegacyBefore int64
	// ConfirmedFirstSeq > 0 is the first_seq the operator confirmed from outside the database: a prefix that retention
	// does not explain is accepted while the first remaining seq is not above it. It has no effect above the chain head.
	ConfirmedFirstSeq int64
	// AcceptedGaps are holes the operator investigated: each is accepted only between exactly these two rows.
	AcceptedGaps []GapRef
}

// GapRef names a hole by the sequence numbers of the rows on both sides.
type GapRef struct {
	PrevSeq int64
	NextSeq int64
}

// maxRetentionMonths keeps a setting written by the app login from overflowing the date arithmetic.
const maxRetentionMonths = 12 * 1000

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

// chainRow is one chained event with its audit_pii row, if it has one.
type chainRow struct {
	ID            uuid.UUID
	Seq           int64
	OccurredAt    time.Time
	ActorType     string
	ActorID       *uuid.UUID
	SessionIDHash []byte
	Action        string
	Module        string
	TargetType    string
	TargetID      *uuid.UUID
	ScopeModule   *string
	ScopeKind     *string
	ScopeID       *uuid.UUID
	Result        string
	Changes       []byte
	Reason        string
	BatchID       *uuid.UUID
	RequestID     string
	PiiDigest     []byte
	PrevHash      []byte
	EventHash     []byte

	HasPII       bool
	Ip           string
	UserAgent    string
	ActorName    string
	ActorEmail   string
	AnonymizedAt *time.Time
}

// forEachChainRow calls fn for every chained event in seq order. It is ONE query, read as it arrives: no pages (which
// re-plan the join and can skip a row that shares the seq of a page edge), no lower bound on seq, and memory does not
// grow with the chain. The LEFT JOIN keeps events whose audit_pii row is gone. fn must not query db, and the row is
// reused by the next call.
func forEachChainRow(ctx context.Context, db store.DBTX, fn func(*chainRow)) error {
	rows, err := db.Query(ctx, `
		SELECT e.id, e.seq, e.occurred_at, e.actor_type, e.actor_id, e.session_id_hash, e.action, e.module,
		       e.target_type, e.target_id, e.scope_module, e.scope_kind, e.scope_id,
		       e.result, e.changes, e.reason, e.batch_id, e.request_id, e.pii_digest, e.prev_hash, e.event_hash,
		       p.ip, p.user_agent, p.actor_name, p.actor_email, p.anonymized_at
		FROM core.audit_events e
		LEFT JOIN core.audit_pii p ON p.audit_event_id = e.id AND p.occurred_at = e.occurred_at
		WHERE e.event_hash IS NOT NULL
		ORDER BY e.seq, e.occurred_at, e.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r chainRow
		var ip, ua, name, email *string
		if err := rows.Scan(&r.ID, &r.Seq, &r.OccurredAt, &r.ActorType, &r.ActorID, &r.SessionIDHash, &r.Action, &r.Module,
			&r.TargetType, &r.TargetID, &r.ScopeModule, &r.ScopeKind, &r.ScopeID, &r.Result, &r.Changes, &r.Reason,
			&r.BatchID, &r.RequestID, &r.PiiDigest, &r.PrevHash, &r.EventHash,
			&ip, &ua, &name, &email, &r.AnonymizedAt); err != nil {
			return err
		}
		if ip != nil && ua != nil && name != nil && email != nil { // NOT NULL columns: all nil together
			r.HasPII, r.Ip, r.UserAgent, r.ActorName, r.ActorEmail = true, *ip, *ua, *name, *email
		}
		fn(&r)
	}
	return rows.Err()
}

// anonymizedUsers reads the privacy.anonymize markers: user id -> whether at least one of its markers is chained.
func anonymizedUsers(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, `SELECT target_id, bool_or(event_hash IS NOT NULL) FROM core.audit_events
		WHERE action = 'privacy.anonymize' AND result = 'success' AND target_id IS NOT NULL GROUP BY target_id`)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	var id uuid.UUID
	var chained bool
	_, err = pgx.ForEachRow(rows, []any{&id, &chained}, func() error {
		out[id] = chained
		return nil
	})
	return out, err
}

// scrubbedShape reports whether the PII of r is what the anonymization writes (privacy.AnonymizeAuditPII and
// anonymize-copy): user agent, name and e-mail empty, the IP empty or cut to its /24 or /48, anonymized_at set.
func scrubbedShape(r *chainRow) bool {
	if r.AnonymizedAt == nil || r.UserAgent != "" || r.ActorName != "" || r.ActorEmail != "" {
		return false
	}
	if r.Ip == "" {
		return true
	}
	p, err := netip.ParsePrefix(r.Ip)
	if err != nil || p != p.Masked() || p.String() != r.Ip {
		return false
	}
	a := p.Addr()
	return a.Is4() && p.Bits() == 24 || a.Is6() && !a.Is4In6() && p.Bits() == 48
}

// VerifyChain validates the hash chain and pii_digest consistency (AUD-07).
// A pii_digest mismatch is accepted ONLY when audit_pii holds what the anonymization writes (scrubbedShape) and a
// privacy.anonymize event exists for that user.
// Runs in a REPEATABLE READ read-only transaction so live writes during the read cannot cause false-positive
// chain_head_mismatch errors.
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
	res := &VerifyResult{Valid: true, limit: opts.MaxMismatches}
	if m := opts.RetentionMonths; m > 0 {
		res.RetentionMonths, res.RetentionSource = m, "config"
		if v, ok := RetentionMonthsSetting(ctx, tx); ok && v > m {
			res.RetentionMonths, res.RetentionSource = v, "setting"
		}
		res.RetentionMonths = min(res.RetentionMonths, maxRetentionMonths)
	}
	anonymized, err := anonymizedUsers(ctx, tx)
	if err != nil {
		return nil, err
	}
	q := store.New(tx)
	epoch, err := q.GetHMACEpoch(ctx)
	if err != nil {
		return nil, err
	}
	head, err := q.GetChainHead(ctx)
	if err != nil {
		return nil, err
	}
	res.HeadSeq, res.HeadHash, res.HMACFromSeq = head.LastSeq, hex.EncodeToString(head.LastHash), epoch
	if opts.LegacyBefore > 0 && epoch > opts.LegacyBefore {
		res.fail(VerifyMismatch{Seq: epoch, Reason: "epoch_above_confirmed"})
	}

	aware := res.RetentionMonths > 0
	cutoff := s.now().AddDate(0, -res.RetentionMonths, 0) // as RunRetention: a month goes when it ends at or before it
	var expectedPrev []byte
	var lastID uuid.UUID
	var lastSeq int64
	var lastHash []byte
	var firstAt, lastAt, oldest time.Time
	// Holes that may be retention's, by month boundary; decided once the oldest remaining row is known.
	type hole struct {
		n           int // accepted holes, with their first mismatches in case the boundary is not the oldest
		first       []VerifyMismatch
		gaps        []ChainGap
		unexplained []ChainGap
		firstBad    []VerifyMismatch
		bad         int
	}
	keep := func(list []VerifyMismatch, m VerifyMismatch) []VerifyMismatch {
		if opts.MaxMismatches <= 0 || len(list) < opts.MaxMismatches {
			list = append(list, m)
		}
		return list
	}
	holes := map[time.Time]*hole{}
	anchorStatus := make([]string, len(opts.Anchors))
	type anchorIn struct {
		month       time.Time
		unexplained bool
	}
	anchorHole := map[int]anchorIn{}
	// checkLink judges a row that does not follow the one before it: a hole the operator accepted, one that retention
	// may have left (decided at the end), or a mismatch.
	checkLink := func(r *chainRow, m VerifyMismatch) {
		jump := r.Seq > lastSeq+1
		accepted := jump && slices.Contains(opts.AcceptedGaps, GapRef{PrevSeq: lastSeq, NextSeq: r.Seq})
		gap := ChainGap{PrevSeq: lastSeq, NextSeq: r.Seq, Missing: r.Seq - lastSeq - 1}
		if accepted {
			res.AcceptedGaps = append(res.AcceptedGaps, gap)
		}
		b := monthStart(lastAt)
		if !aware || !jump || m.Reason != "prev_hash_mismatch" || b.After(cutoff) || !monthStart(r.OccurredAt).Equal(b) {
			if !accepted {
				res.fail(m)
			}
			return
		}
		nearPrev, nearNext := lastAt.Sub(b) < retentionSlack, r.OccurredAt.Sub(b) < retentionSlack
		explained := nearPrev && nearNext
		// An anchor in a hole with neither side near the boundary stays row_missing: it shows that the event existed.
		if nearPrev || nearNext {
			for i, a := range opts.Anchors {
				if a.Seq > lastSeq && a.Seq < r.Seq {
					anchorHole[i] = anchorIn{month: b, unexplained: !explained}
				}
			}
		}
		if accepted {
			return
		}
		h := holes[b]
		if h == nil {
			h = &hole{}
			holes[b] = h
		}
		if explained {
			h.n++
			h.first = keep(h.first, m)
			h.gaps = append(h.gaps, gap)
		} else {
			h.bad++
			h.firstBad = keep(h.firstBad, m)
			h.unexplained = append(h.unexplained, gap)
		}
	}
	err = forEachChainRow(ctx, tx, func(r *chainRow) {
		if r.Seq < 1 { // the chain starts at 1
			res.fail(VerifyMismatch{Seq: r.Seq, EventID: r.ID, Reason: "seq_invalid"})
		}
		if res.Checked > 0 {
			// Every writer numbers a row head+1 and links it to the head, so a row that follows the one before it has both.
			reason := ""
			switch {
			case !bytes.Equal(r.PrevHash, expectedPrev):
				reason = "prev_hash_mismatch"
			case r.Seq != lastSeq+1:
				reason = "seq_gap" // the link holds, the numbering does not: the head row was rewritten
			}
			if reason != "" {
				checkLink(r, VerifyMismatch{Seq: r.Seq, PrevSeq: lastSeq, EventID: r.ID, Reason: reason})
			}
		}
		if res.Checked == 0 {
			res.FirstSeq, firstAt, oldest = r.Seq, r.OccurredAt, r.OccurredAt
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
		// `partitions` deletes the audit_pii of an expired month before it detaches the partition.
		piiExpired := aware && !monthStart(r.OccurredAt).AddDate(0, 1, 0).After(cutoff)
		s.verifyRow(r, epoch, anonymized, piiExpired, res)
		expectedPrev = r.EventHash
		lastID, lastSeq, lastHash, lastAt = r.ID, r.Seq, r.EventHash, r.OccurredAt
	})
	if err != nil {
		return nil, err
	}
	// Retention removes whole months from the oldest end: only a hole at the boundary where the remaining rows start
	// can be its doing.
	boundary := monthStart(oldest)
	for b, h := range holes {
		if b.Equal(boundary) {
			res.RetentionGaps += h.n
			res.Gaps, res.UnexplainedGaps = h.gaps, h.unexplained
			continue
		}
		for _, list := range [][]VerifyMismatch{h.first, h.firstBad} {
			for _, m := range list {
				res.fail(m)
			}
		}
		res.MismatchCount += h.n - len(h.first) + h.bad - len(h.firstBad)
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
	// Retention explains rows gone from the start only when what remains reaches back past the retention period.
	expired := aware && res.Checked > 0 && !boundary.After(cutoff)
	if res.Checked > 0 {
		res.OldestOccurredAt = &oldest
		if aware && res.FirstSeq > 1 && !expired {
			// A value above the head was never a first_seq of this chain: it would permit any later deletion.
			res.PrefixAccepted = res.FirstSeq <= opts.ConfirmedFirstSeq && opts.ConfirmedFirstSeq <= head.LastSeq
			res.PrefixMissing = !res.PrefixAccepted
		}
	}
	// Every event without event_hash, wherever its occurred_at (which the writer sets): the app writes one only while the
	// chain is off, and anyone who can insert into the table can add one.
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE occurred_at > $1),
			max(occurred_at) FILTER (WHERE occurred_at > $1)
		FROM core.audit_events WHERE event_hash IS NULL`, firstAt).Scan(&res.UnchainedTotal, &res.UnchainedAfterStart,
		&res.UnchainedNewest); err != nil {
		return nil, err
	}
	if res.Checked == 0 {
		res.UnchainedAfterStart, res.UnchainedNewest = 0, nil
	}
	// An anchored row that is gone counts as retired only when it lies before the remaining rows (or in an accepted
	// hole) and retention explains that: deleting up to a recent anchor does not pass as that.
	for i, a := range opts.Anchors {
		status := anchorStatus[i]
		in, inHole := anchorHole[i]
		inHole = inHole && in.month.Equal(boundary)
		switch {
		case head.LastSeq < a.Seq:
			status = AnchorHeadBehind
		case status != "":
		case inHole && in.unexplained:
			status = AnchorUnexplained
		case expired && (a.Seq < res.FirstSeq || inHole):
			status = AnchorRetired
		default:
			status = AnchorRowMissing
		}
		res.Anchors = append(res.Anchors, AnchorResult{Seq: a.Seq, Status: status})
		if status != AnchorOK && status != AnchorRetired && status != AnchorUnexplained {
			res.fail(VerifyMismatch{Seq: a.Seq, Reason: "anchor_" + status})
		}
	}
	return res, nil
}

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

// verifyRow checks one event's hash and PII; piiExpired says a missing audit_pii row is retention's doing.
func (s *Service) verifyRow(r *chainRow, epoch int64, anonymized map[uuid.UUID]bool, piiExpired bool, res *VerifyResult) {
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
	if !hashMatched {
		res.fail(VerifyMismatch{Seq: r.Seq, EventID: r.ID, Reason: "event_hash_mismatch"})
	} else if r.Seq < epoch {
		res.LegacyUnkeyed++
	}
	if !r.HasPII {
		if piiExpired {
			res.PIIRemovedByRetention++
		} else {
			res.fail(VerifyMismatch{Seq: r.Seq, EventID: r.ID, Reason: "pii_missing"})
		}
		return
	}
	for _, k := range keys {
		if bytes.Equal(ComputePIIDigest(k, r.Ip, r.UserAgent, r.ActorName, r.ActorEmail), r.PiiDigest) {
			return
		}
	}
	if r.ActorID != nil && scrubbedShape(r) {
		if chained, ok := anonymized[*r.ActorID]; ok {
			res.AcceptedAnonymized++
			if !chained {
				res.AcceptedAnonymizedUnchained++
			}
			return
		}
	}
	res.fail(VerifyMismatch{Seq: r.Seq, EventID: r.ID, Reason: "pii_digest_mismatch"})
}
