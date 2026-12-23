package metrics

import "github.com/prometheus/client_golang/prometheus"

// BestEffortOps are the label values of webkit_best_effort_failures_total (CQ-01). Each is a constant declared in the
// code, never a value from a request, so the label cannot grow without bound; an op missing from this list is counted
// as BestEffortOther. Every op is pre-initialized at 0 so increase() sees the first failure.
const (
	OpNotifySend        = "notify.send"
	OpInviteMail        = "iam.invite_mail"
	OpMFAResetMail      = "iam.mfa_reset_mail"
	OpPasswordResetMail = "iam.password_reset_mail"
	OpEmailChangeNotice = "auth.email_change_notice"
	OpImportRowDecode   = "dataio.import_row_decode"
	OpStoredDecode      = "stored.decode"
	BestEffortOther     = "other"
)

var BestEffortOps = []string{OpNotifySend, OpInviteMail, OpMFAResetMail, OpPasswordResetMail, OpEmailChangeNotice, OpImportRowDecode, OpStoredDecode, BestEffortOther}

// BestEffortFailures counts steps that failed after their main side effect was already committed and were logged
// instead of returned (docs/DECISIONS.md, "Chính sách lỗi sau side-effect").
var BestEffortFailures = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "webkit_best_effort_failures_total",
	Help: "Best-effort steps that failed after the main side effect was committed, by op."}, []string{"op"})

func init() {
	for _, op := range BestEffortOps {
		BestEffortFailures.WithLabelValues(op)
	}
}

// BestEffortOp maps op to a known label value, or BestEffortOther.
func BestEffortOp(op string) string {
	for _, o := range BestEffortOps {
		if o == op {
			return o
		}
	}
	return BestEffortOther
}
