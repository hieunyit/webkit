package webkit

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
)

const auditVerifyUsage = "usage: audit-verify [--json] [--anchor SEQ:HASH]... [--legacy-before SEQ] [--first-seq SEQ] [--accept-gap PREV:NEXT]... [--accept-unchained N]"

// auditVerifyInvalidStatus is the exit status of "the chain is invalid", and of nothing else. Every other failure of the
// command (bad usage, config, database, key: the chain was not checked) exits 1 like any command, and a panic 2.
const auditVerifyInvalidStatus = 3

// auditVerifyMaxMismatches bounds the mismatches kept and printed; all of them are counted.
const auditVerifyMaxMismatches = 20

type auditChainInvalid struct{ mismatches int }

func (e auditChainInvalid) Error() string {
	return fmt.Sprintf("audit-verify: the audit chain is INVALID (mismatches: %d)", e.mismatches)
}

func (auditChainInvalid) exitStatus() int { return auditVerifyInvalidStatus }

type anchorFlag []audit.Anchor

func (f *anchorFlag) String() string { return "" }

func (f *anchorFlag) Set(v string) error {
	seqText, hashText, ok := strings.Cut(strings.TrimSpace(v), ":")
	seq, err := strconv.ParseInt(seqText, 10, 64)
	hash, herr := hex.DecodeString(hashText)
	if !ok || err != nil || herr != nil || seq < 1 || len(hash) != 32 {
		return errors.New("want SEQ:HASH, the sequence number and the 64 hex digits of its hash")
	}
	*f = append(*f, audit.Anchor{Seq: seq, Hash: hash})
	return nil
}

type gapFlag []audit.GapRef

func (f *gapFlag) String() string { return "" }

func (f *gapFlag) Set(v string) error {
	prevText, nextText, ok := strings.Cut(strings.TrimSpace(v), ":")
	prev, err := strconv.ParseInt(prevText, 10, 64)
	next, nerr := strconv.ParseInt(nextText, 10, 64)
	if !ok || err != nil || nerr != nil || prev < 1 || next-1 <= prev {
		return errors.New("want PREV:NEXT, the sequence numbers on both sides of a hole (NEXT at least PREV+2)")
	}
	*f = append(*f, audit.GapRef{PrevSeq: prev, NextSeq: next})
	return nil
}

// Results of auditVerifyReport.Result. Exit status 0 is auditVerifyValid only, 3 auditVerifyInvalid only; every other
// result exits 1.
const (
	auditVerifyValid             = "valid"
	auditVerifyInvalid           = "invalid"               // evidence of tampering (or the wrong key)
	auditVerifyPrefixMissing     = "prefix_missing"        // the oldest events are gone and retention does not explain it
	auditVerifyUnexplainedGap    = "unexplained_gap"       // a hole that retention may or may not have left
	auditVerifyLegacyUnconfirmed = "legacy_unconfirmed"    // rows accepted by the unkeyed hash, without --legacy-before
	auditVerifyUnchained         = "unchained_unconfirmed" // more events without event_hash than --accept-unchained
	auditVerifyAnchorRetired     = "anchor_retired"        // an anchor could not be checked
	auditVerifyEmpty             = "empty"                 // no chained event: nothing was verified
	auditVerifyError             = "error"                 // the chain was not checked
)

// auditVerifyNotProven says, for each result that exits 1 after a check, what was not proven.
var auditVerifyNotProven = map[string]string{
	auditVerifyPrefixMissing: "the oldest events are gone and retention does not explain it (the legitimate causes: the retention " +
		"period was raised after an earlier drop, or no chained event dates from the month of the retention cutoff): confirm " +
		"that from outside the database and pass --first-seq",
	auditVerifyUnexplainedGap: "there is a hole in the oldest month that retention may or may not have left: investigate it, " +
		"then pass --accept-gap",
	auditVerifyLegacyUnconfirmed: "rows were accepted by the unkeyed legacy hash, which anyone who can write the tables can compute: " +
		"confirm the epoch from outside the database and pass --legacy-before",
	auditVerifyUnchained: "there are events without event_hash, which nothing verifies: the app writes them only while the chain " +
		"is off, and anyone who can write the tables can add one, with any date: confirm from outside the database that the " +
		"chain was off when they were written, then pass --accept-unchained with their number (unchained_total)",
	auditVerifyAnchorRetired: "an anchored event was removed by retention, so that anchor was not checked: use a newer one",
	auditVerifyEmpty:         "there is no chained event",
}

const auditVerifyKeyHint = "check first that WEBKIT_KEYS_AUDIT_HMAC and WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS are those of the app pods"

// auditVerifyReport is the object --json prints.
type auditVerifyReport struct {
	Result string `json:"result"`
	// NotProven lists every reason the chain is not proven; Result is the first one unless it is "invalid".
	NotProven          []string `json:"not_proven,omitempty"`
	Hint               string   `json:"hint,omitempty"`
	TamperEvidence     string   `json:"tamper_evidence,omitempty"`
	Checked            int      `json:"checked"`
	AcceptedAnonymized int      `json:"accepted_anonymized"`
	// AcceptedAnonymizedUnchained: see audit.VerifyResult, as for the fields below.
	AcceptedAnonymizedUnchained int                    `json:"accepted_anonymized_unchained"`
	PIIRemovedByRetention       int                    `json:"pii_removed_by_retention"`
	RetentionGaps               int                    `json:"retention_gaps"`
	Gaps                        []audit.ChainGap       `json:"gaps,omitempty"`
	UnexplainedGaps             []audit.ChainGap       `json:"unexplained_gaps,omitempty"`
	AcceptedGaps                []audit.ChainGap       `json:"accepted_gaps,omitempty"` // by --accept-gap
	PrefixAccepted              bool                   `json:"prefix_accepted,omitempty"`
	FirstSeqConfirmed           int64                  `json:"first_seq_confirmed,omitempty"` // --first-seq
	RetentionMonths             int                    `json:"retention_months,omitempty"`
	RetentionSource             string                 `json:"retention_source,omitempty"`
	FirstSeq                    int64                  `json:"first_seq,omitempty"`
	OldestOccurredAt            *time.Time             `json:"oldest_occurred_at,omitempty"`
	HMACFromSeq                 int64                  `json:"hmac_from_seq,omitempty"`
	LegacyUnkeyed               int                    `json:"legacy_unkeyed"`
	LegacyBefore                int64                  `json:"legacy_before,omitempty"`
	UnchainedAfterStart         int64                  `json:"unchained_after_start"`
	UnchainedNewest             *time.Time             `json:"unchained_newest,omitempty"`
	UnchainedTotal              int64                  `json:"unchained_total"`
	UnchainedAccepted           int64                  `json:"unchained_accepted,omitempty"` // --accept-unchained
	HeadSeq                     int64                  `json:"head_seq"`
	HeadHash                    string                 `json:"head_hash,omitempty"`
	NextAnchor                  string                 `json:"next_anchor,omitempty"` // only for "valid" and "anchor_retired"
	Anchors                     []audit.AnchorResult   `json:"anchors,omitempty"`
	MismatchCount               int                    `json:"mismatch_count"`
	Mismatches                  []audit.VerifyMismatch `json:"mismatches,omitempty"`
	Error                       string                 `json:"error,omitempty"`
}

// cliAuditVerify implements `audit-verify`: it checks the audit hash chain (audit.Service.VerifyChainWith) and the
// anchors kept outside the database. It does not migrate, build the app (plugin sync writes), start workers or write:
// it connects and initialises the audit component alone, which loads the HMAC keys as `serve` does. Logs go to stderr,
// so that stdout holds the report only.
func (a *App) cliAuditVerify(ctx context.Context, args []string) error {
	a.log = newLogger(os.Stderr, a.cfg)
	slog.SetDefault(a.log)
	fs := flag.NewFlagSet("audit-verify", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print one JSON object")
	var anchors anchorFlag
	fs.Var(&anchors, "anchor", "SEQ:HASH of an earlier head, kept outside the database (repeatable)")
	legacyBefore := fs.Int64("legacy-before", 0, "rows with a lower sequence number may carry the unkeyed hash (confirmed outside the database)")
	firstSeq := fs.Int64("first-seq", 0, "accept that the events before the first remaining one are gone while its sequence number is not above this")
	var gaps gapFlag
	fs.Var(&gaps, "accept-gap", "PREV:NEXT, a hole that was investigated (repeatable)")
	acceptUnchained := fs.Int64("accept-unchained", 0, "accept at most this many events without event_hash (confirmed outside the database to date from periods with the chain off)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w (%s)", err, auditVerifyUsage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (%s)", fs.Arg(0), auditVerifyUsage)
	}
	var bad string
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "legacy-before" && *legacyBefore < 1 || f.Name == "first-seq" && *firstSeq < 1 ||
			f.Name == "accept-unchained" && *acceptUnchained < 0 {
			bad = f.Name
		}
	})
	if bad != "" {
		if bad == "accept-unchained" {
			return fmt.Errorf("--accept-unchained must be a number of events, 0 or more (%s)", auditVerifyUsage)
		}
		return fmt.Errorf("--%s must be a sequence number of 1 or more (%s)", bad, auditVerifyUsage)
	}
	rep, err := a.verifyAuditChain(ctx, audit.VerifyOptions{Anchors: anchors, LegacyBefore: *legacyBefore,
		ConfirmedFirstSeq: *firstSeq, AcceptedGaps: gaps}, *acceptUnchained)
	if err != nil {
		if *asJSON {
			_ = json.NewEncoder(os.Stdout).Encode(auditVerifyReport{Result: auditVerifyError, Error: err.Error()})
		}
		return fmt.Errorf("audit-verify: could not check the audit chain: %w", err)
	}
	if *asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(rep); err != nil {
			return err
		}
	} else {
		printAuditVerify(rep)
	}
	switch rep.Result {
	case auditVerifyValid:
		return nil
	case auditVerifyInvalid:
		return auditChainInvalid{rep.MismatchCount}
	}
	return fmt.Errorf("audit-verify: not verified (%s): %s", rep.Result, auditVerifyNotProven[rep.Result])
}

// verifyAuditChain runs the check with the operator's flags in opts; it sets the mismatch bound and the retention.
// acceptUnchained is --accept-unchained: how many events without event_hash the operator confirmed.
func (a *App) verifyAuditChain(ctx context.Context, opts audit.VerifyOptions, acceptUnchained int64) (*auditVerifyReport, error) {
	if err := a.cfg.Validate(); err != nil {
		return nil, err
	}
	if err := a.Connect(ctx); err != nil {
		return nil, err
	}
	defer a.Close()
	section := a.cfg.Section("audit")
	// Without a configured key the component makes up a random one outside production: every event would look forged.
	if os.Getenv("WEBKIT_KEYS_AUDIT_HMAC") == "" && a.cfg.Keys.AuditHMAC == "" && section.String("hmac_key", "") == "" {
		return nil, audit.ErrNoHMACKey
	}
	mod := audit.New()
	if err := mod.Init(ctx, module.Deps{DB: a.pool, Config: section, Log: a.log, Clock: module.ClockFunc(time.Now)}); err != nil {
		return nil, err
	}
	months := a.cfg.Audit.RetentionMonths
	if months <= 0 {
		months = 12
	}
	svc := mod.Service()
	opts.MaxMismatches, opts.RetentionMonths = auditVerifyMaxMismatches, months
	vr, err := svc.VerifyChainWith(ctx, opts)
	if err != nil {
		return nil, err
	}
	rep := &auditVerifyReport{Result: auditVerifyValid, TamperEvidence: "none", Checked: vr.Checked,
		AcceptedAnonymized: vr.AcceptedAnonymized, AcceptedAnonymizedUnchained: vr.AcceptedAnonymizedUnchained,
		PIIRemovedByRetention: vr.PIIRemovedByRetention, RetentionGaps: vr.RetentionGaps, Gaps: vr.Gaps,
		UnexplainedGaps: vr.UnexplainedGaps, RetentionMonths: vr.RetentionMonths, RetentionSource: vr.RetentionSource,
		FirstSeq: vr.FirstSeq, OldestOccurredAt: vr.OldestOccurredAt, HMACFromSeq: vr.HMACFromSeq,
		LegacyUnkeyed: vr.LegacyUnkeyed, LegacyBefore: opts.LegacyBefore, UnchainedAfterStart: vr.UnchainedAfterStart,
		UnchainedNewest: vr.UnchainedNewest, UnchainedTotal: vr.UnchainedTotal, UnchainedAccepted: acceptUnchained, HeadSeq: vr.HeadSeq, HeadHash: vr.HeadHash,
		AcceptedGaps: vr.AcceptedGaps, PrefixAccepted: vr.PrefixAccepted, FirstSeqConfirmed: opts.ConfirmedFirstSeq,
		Anchors: vr.Anchors, MismatchCount: vr.MismatchCount, Mismatches: vr.Mismatches}
	if svc.TamperEvidence {
		rep.TamperEvidence = "hash_chain"
	}
	notProven := func(result string, is bool) {
		if is {
			rep.NotProven = append(rep.NotProven, result)
		}
	}
	notProven(auditVerifyPrefixMissing, vr.PrefixMissing)
	notProven(auditVerifyUnexplainedGap, len(vr.UnexplainedGaps) > 0)
	notProven(auditVerifyLegacyUnconfirmed, vr.LegacyUnkeyed > 0 && opts.LegacyBefore == 0)
	notProven(auditVerifyUnchained, vr.Checked > 0 && vr.UnchainedTotal > acceptUnchained)
	retired := false
	for _, an := range vr.Anchors {
		retired = retired || an.Status == audit.AnchorRetired
	}
	notProven(auditVerifyAnchorRetired, retired)
	notProven(auditVerifyEmpty, vr.Checked == 0 && vr.Valid)
	switch {
	case !vr.Valid:
		rep.Result = auditVerifyInvalid
		for _, m := range vr.Mismatches {
			if m.Reason == "event_hash_mismatch" || m.Reason == "pii_digest_mismatch" {
				rep.Hint = auditVerifyKeyHint
			}
		}
	case len(rep.NotProven) > 0:
		rep.Result = rep.NotProven[0]
	}
	if (rep.Result == auditVerifyValid || rep.Result == auditVerifyAnchorRetired) && vr.Checked > 0 {
		rep.NextAnchor = strconv.FormatInt(vr.HeadSeq, 10) + ":" + vr.HeadHash
	}
	return rep, nil
}

func printAuditVerify(r *auditVerifyReport) {
	switch r.Result {
	case auditVerifyValid:
		fmt.Println("audit chain: valid")
	case auditVerifyInvalid:
		fmt.Println("audit chain: INVALID")
	default:
		fmt.Printf("audit chain: NOT VERIFIED (%s)\n", r.Result)
	}
	for _, n := range r.NotProven {
		fmt.Printf("not proven (%s): %s\n", n, auditVerifyNotProven[n])
	}
	fmt.Printf("tamper_evidence: %s\n", r.TamperEvidence)
	fmt.Printf("events checked: %d (anonymized PII accepted: %d, retention gaps accepted: %d)\n", r.Checked, r.AcceptedAnonymized, r.RetentionGaps)
	fmt.Printf("retention: %d months (from the %s)\n", r.RetentionMonths, r.RetentionSource)
	if r.OldestOccurredAt != nil {
		fmt.Printf("first_seq: %d, oldest occurred_at: %s\n", r.FirstSeq, r.OldestOccurredAt.UTC().Format(time.RFC3339))
	}
	fmt.Printf("unkeyed legacy epoch: below seq %d, rows accepted by the unkeyed hash: %d\n", r.HMACFromSeq, r.LegacyUnkeyed)
	if r.PIIRemovedByRetention > 0 {
		fmt.Printf("rows whose PII retention already removed: %d\n", r.PIIRemovedByRetention)
	}
	if r.AcceptedAnonymizedUnchained > 0 {
		fmt.Printf("anonymized PII accepted on an unchained privacy.anonymize marker: %d\n", r.AcceptedAnonymizedUnchained)
	}
	if r.UnchainedTotal > 0 || r.UnchainedAccepted > 0 {
		fmt.Printf("events without event_hash (not verified): %d, accepted by --accept-unchained: %d\n", r.UnchainedTotal, r.UnchainedAccepted)
	}
	if r.UnchainedAfterStart > 0 {
		fmt.Printf("of them after the start of the chain: %d, newest %s\n", r.UnchainedAfterStart, r.UnchainedNewest.UTC().Format(time.RFC3339))
	}
	for _, g := range r.Gaps {
		fmt.Printf("retention gap: after seq %d, before seq %d, %d missing\n", g.PrevSeq, g.NextSeq, g.Missing)
	}
	if r.PrefixAccepted {
		fmt.Printf("accepted by --first-seq %d: the events before seq %d are gone and retention does not explain it\n", r.FirstSeqConfirmed, r.FirstSeq)
	}
	for _, g := range r.AcceptedGaps {
		fmt.Printf("accepted by --accept-gap: after seq %d, before seq %d, %d missing\n", g.PrevSeq, g.NextSeq, g.Missing)
	}
	for _, g := range r.UnexplainedGaps {
		fmt.Printf("unexplained gap: after seq %d, before seq %d, %d missing\n", g.PrevSeq, g.NextSeq, g.Missing)
	}
	if r.HeadSeq > 0 {
		label := "head"
		if r.NextAnchor == "" {
			label = "head (not an anchor)"
		}
		fmt.Printf("%s: %d:%s\n", label, r.HeadSeq, r.HeadHash)
	}
	for _, an := range r.Anchors {
		fmt.Printf("anchor %d: %s\n", an.Seq, an.Status)
	}
	if r.MismatchCount > 0 {
		fmt.Printf("mismatches: %d (first %d shown)\n", r.MismatchCount, len(r.Mismatches))
		for _, m := range r.Mismatches {
			after := ""
			if m.PrevSeq > 0 {
				after = fmt.Sprintf(" (after seq %d)", m.PrevSeq)
			}
			fmt.Printf("  seq=%d event_id=%s %s%s\n", m.Seq, m.EventID, m.Reason, after)
		}
	}
	if r.Hint != "" {
		fmt.Println(r.Hint)
	}
	if r.NextAnchor != "" {
		fmt.Printf("keep outside the database and pass next time: --anchor %s\n", r.NextAnchor)
	}
}
