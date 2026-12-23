package besteffort

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

func ctxWithBuf() (context.Context, *bytes.Buffer) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))
	return wklog.WithLogger(context.Background(), l), &buf
}

func count(op string) float64 {
	var m dto.Metric
	if err := metrics.BestEffortFailures.WithLabelValues(op).Write(&m); err != nil {
		panic(err)
	}
	return m.GetCounter().GetValue()
}

func TestDoNilErrIsSilent(t *testing.T) {
	ctx, buf := ctxWithBuf()
	before := count(OpInviteMail)
	if Do(ctx, OpInviteMail, nil, "user_id", "u1") {
		t.Fatal("nil err reported as failure")
	}
	if buf.Len() != 0 || count(OpInviteMail) != before {
		t.Fatalf("nil err logged or counted: %q", buf.String())
	}
}

func TestDoLogsAndCountsOncePerFailure(t *testing.T) {
	ctx, buf := ctxWithBuf()
	before := count(OpInviteMail)
	if !Do(ctx, OpInviteMail, errors.New("550 rejected alice@example.com"), "user_id", "u1", "kind", "invite") {
		t.Fatal("error not reported")
	}
	out := buf.String()
	for _, want := range []string{"level=WARN", "op=iam.invite_mail", "user_id=u1", "kind=invite", "<email>"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q lacks %q", out, want)
		}
	}
	if strings.Contains(out, "alice@example.com") {
		t.Errorf("e-mail address leaked: %q", out)
	}
	if got := count(OpInviteMail) - before; got != 1 {
		t.Fatalf("counter moved by %v, want 1", got)
	}
}

func TestDoUnknownOpUsesOtherLabel(t *testing.T) {
	ctx, _ := ctxWithBuf()
	before := count(metrics.BestEffortOther)
	Do(ctx, "user.supplied.value", errors.New("x"))
	if got := count(metrics.BestEffortOther) - before; got != 1 {
		t.Fatalf("other moved by %v, want 1", got)
	}
}

func TestDoWithoutLoggerAndNilContext(t *testing.T) {
	before := count(OpNotifySend)
	Do(context.Background(), OpNotifySend, errors.New("x")) // default slog logger
	Do(nil, OpNotifySend, errors.New("x"))                  //nolint:staticcheck // SA1012: a nil context must not panic
	if got := count(OpNotifySend) - before; got != 2 {
		t.Fatalf("counter moved by %v, want 2", got)
	}
}

func TestTxNilTxCounts(t *testing.T) {
	ctx, _ := ctxWithBuf()
	before := count(OpNotifySend)
	if !Tx(ctx, OpNotifySend, nil, nil) {
		t.Fatal("nil tx not reported")
	}
	if count(OpNotifySend)-before != 1 {
		t.Fatal("nil tx not counted")
	}
}

func TestEveryDeclaredOpIsInitialized(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(metrics.BestEffortFailures)
	fams, err := reg.Gather()
	if err != nil || len(fams) != 1 {
		t.Fatalf("gather: %v %d", err, len(fams))
	}
	if got := len(fams[0].GetMetric()); got != len(metrics.BestEffortOps) {
		t.Fatalf("series = %d, ops = %d", got, len(metrics.BestEffortOps))
	}
}
