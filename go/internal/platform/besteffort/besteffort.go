// Package besteffort handles a step that fails after the main side effect is already committed and must not undo
// it (a mail sent after the user row exists). Such an error is never dropped with `_ =`: it is logged at Warn with a
// constant op and counted in webkit_best_effort_failures_total. The policy is in docs/DECISIONS.md ("Chính sách lỗi
// sau side-effect"): the default is to return the error; use this only when the step changes no business result, the
// main effect cannot be undone and there is a recovery path (resend, reconcile).
package besteffort

import (
	"context"
	"regexp"

	"github.com/jackc/pgx/v5"

	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// Re-exported ops, so a call site reads besteffort.OpInviteMail. Add a new op to metrics.BestEffortOps first.
const (
	OpNotifySend        = metrics.OpNotifySend
	OpInviteMail        = metrics.OpInviteMail
	OpMFAResetMail      = metrics.OpMFAResetMail
	OpPasswordResetMail = metrics.OpPasswordResetMail
	OpEmailChangeNotice = metrics.OpEmailChangeNotice
	OpDeniedAudit       = metrics.OpDeniedAudit
	OpCSVExportAudit    = metrics.OpCSVExportAudit
	OpBulkReadAudit     = metrics.OpBulkReadAudit
	OpAuditPublish      = metrics.OpAuditPublish
	OpOutcomeAudit      = metrics.OpOutcomeAudit
	OpLogoutAudit       = metrics.OpLogoutAudit
	OpSSOAudit          = metrics.OpSSOAudit
	OpImportRowDecode   = metrics.OpImportRowDecode
	OpStoredDecode      = metrics.OpStoredDecode
	OpHousekeeping      = metrics.OpHousekeeping
	OpIdempotencyDone   = metrics.OpIdempotencyDone
	OpIdempotencyAbort  = metrics.OpIdempotencyAbort
)

var emailRe = regexp.MustCompile(`[^\s<>"'@]+@[^\s<>"'@]+`)

// Do records err when it is not nil: one Warn line (op, err and attrs) and one count for op. It returns err != nil so
// a caller can branch on it. op must be a constant; attrs must carry ids and kinds (user_id, kind), never an address,
// token or name: the error text has e-mail addresses masked, attrs are the caller's responsibility (the log redact
// handler drops keys outside its allowlist). A nil ctx is tolerated.
func Do(ctx context.Context, op string, err error, attrs ...any) bool {
	if err == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	args := append([]any{"op", op, "err", emailRe.ReplaceAllString(err.Error(), "<email>")}, attrs...)
	wklog.FromContext(ctx).Warn("best-effort step failed", args...)
	metrics.BestEffortFailures.WithLabelValues(metrics.BestEffortOp(op)).Inc()
	return true
}

// Tx runs fn inside tx under a savepoint: a failure rolls back only the savepoint (a SQL error would otherwise leave
// tx aborted and lose the committed change) and is handled like Do. A nil tx counts as a failure of op.
func Tx(ctx context.Context, op string, tx pgx.Tx, fn func(pgx.Tx) error, attrs ...any) bool {
	if tx == nil {
		return Do(ctx, op, errNoTx, attrs...)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return Do(ctx, op, err, attrs...)
	}
	if err := fn(sp); err != nil {
		_ = sp.Rollback(ctx) // the savepoint is already failing; the original err is what is reported
		return Do(ctx, op, err, attrs...)
	}
	return Do(ctx, op, sp.Commit(ctx), attrs...)
}

type constErr string

func (e constErr) Error() string { return string(e) }

const errNoTx = constErr("no transaction")
