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

const auditVerifyUsage = "usage: audit-verify [--json] [--anchor SEQ:HASH]..."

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

// Results of auditVerifyReport.Result.
const (
	auditVerifyValid         = "valid"
	auditVerifyInvalid       = "invalid"
	auditVerifyEmpty         = "empty"          // no chained event
	auditVerifyAnchorRetired = "anchor_retired" // the chain is valid, an anchor could not be checked
	auditVerifyError         = "error"          // the chain was not checked
)

// auditVerifyReport is the object --json prints.
type auditVerifyReport struct {
	Result             string                 `json:"result"`
	TamperEvidence     string                 `json:"tamper_evidence,omitempty"`
	Checked            int                    `json:"checked"`
	AcceptedAnonymized int                    `json:"accepted_anonymized"`
	RetentionGaps      int                    `json:"retention_gaps"`
	HeadSeq            int64                  `json:"head_seq"`
	HeadHash           string                 `json:"head_hash,omitempty"`
	NextAnchor         string                 `json:"next_anchor,omitempty"` // never set for a chain that did not verify
	Anchors            []audit.AnchorResult   `json:"anchors,omitempty"`
	MismatchCount      int                    `json:"mismatch_count"`
	Mismatches         []audit.VerifyMismatch `json:"mismatches,omitempty"`
	Error              string                 `json:"error,omitempty"`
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
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w (%s)", err, auditVerifyUsage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (%s)", fs.Arg(0), auditVerifyUsage)
	}
	rep, err := a.verifyAuditChain(ctx, anchors)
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
	switch {
	case rep.Result == auditVerifyInvalid:
		return auditChainInvalid{rep.MismatchCount}
	case rep.Result == auditVerifyAnchorRetired:
		return errors.New("audit-verify: an anchored event was removed by retention, so that anchor was not checked: use a newer one")
	case rep.Result == auditVerifyEmpty && rep.TamperEvidence != "hash_chain":
		return errors.New("audit-verify: nothing was verified: there is no chained event and audit.tamper_evidence is not hash_chain")
	}
	return nil
}

func (a *App) verifyAuditChain(ctx context.Context, anchors []audit.Anchor) (*auditVerifyReport, error) {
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
	vr, err := svc.VerifyChainWith(ctx, audit.VerifyOptions{MaxMismatches: auditVerifyMaxMismatches, Anchors: anchors, RetentionMonths: months})
	if err != nil {
		return nil, err
	}
	rep := &auditVerifyReport{Result: auditVerifyValid, TamperEvidence: "none", Checked: vr.Checked,
		AcceptedAnonymized: vr.AcceptedAnonymized, RetentionGaps: vr.RetentionGaps, HeadSeq: vr.HeadSeq, HeadHash: vr.HeadHash,
		Anchors: vr.Anchors, MismatchCount: vr.MismatchCount, Mismatches: vr.Mismatches}
	if svc.TamperEvidence {
		rep.TamperEvidence = "hash_chain"
	}
	for _, an := range vr.Anchors {
		if an.Status == audit.AnchorRetired {
			rep.Result = auditVerifyAnchorRetired
		}
	}
	switch {
	case !vr.Valid:
		rep.Result = auditVerifyInvalid
	case vr.Checked == 0 && rep.Result == auditVerifyValid:
		rep.Result = auditVerifyEmpty
	}
	if rep.Result != auditVerifyInvalid && vr.Checked > 0 {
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
	case auditVerifyEmpty:
		fmt.Println("audit chain: no chained event, nothing was verified")
	case auditVerifyAnchorRetired:
		fmt.Println("audit chain: valid, but an anchor could not be checked (removed by retention)")
	}
	fmt.Printf("tamper_evidence: %s\n", r.TamperEvidence)
	fmt.Printf("events checked: %d (anonymized PII accepted: %d, retention gaps accepted: %d)\n", r.Checked, r.AcceptedAnonymized, r.RetentionGaps)
	if r.HeadSeq > 0 {
		fmt.Printf("head: %d:%s\n", r.HeadSeq, r.HeadHash)
	}
	for _, an := range r.Anchors {
		fmt.Printf("anchor %d: %s\n", an.Seq, an.Status)
	}
	if r.MismatchCount > 0 {
		fmt.Printf("mismatches: %d (first %d shown)\n", r.MismatchCount, len(r.Mismatches))
		for _, m := range r.Mismatches {
			fmt.Printf("  seq=%d event_id=%s %s\n", m.Seq, m.EventID, m.Reason)
		}
		fmt.Println("check first that WEBKIT_KEYS_AUDIT_HMAC and WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS are those of the app pods")
	}
	if r.NextAnchor != "" {
		fmt.Printf("keep outside the database and pass next time: --anchor %s\n", r.NextAnchor)
	}
}
