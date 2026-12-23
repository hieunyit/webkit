package auth

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"

	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// noticeFails rejects the notice to the old address and passes every other template to next.
type noticeFails struct{ next Mailer }

func (m noticeFails) Send(ctx context.Context, to, template string, data map[string]any) error {
	if template == "auth.email_change_notice" {
		return errors.New("550 rejected " + to)
	}
	return m.next.Send(ctx, to, template, data)
}

// CQ-02: a failed notice to the old address does not fail the email change request; it is logged and counted.
func TestCQ02_EmailChangeNoticeFailureIsLoggedAndCounted(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "old@corp.vn", "active")
	f.s.Mailer = noticeFails{next: f}
	var buf bytes.Buffer
	f.s.Log = wklog.NewWithOptions(&buf, wklog.Options{Level: "info", Allowlist: true})
	count := func() float64 {
		var m dto.Metric
		if err := metrics.BestEffortFailures.WithLabelValues(metrics.OpEmailChangeNotice).Write(&m); err != nil {
			t.Fatal(err)
		}
		return m.GetCounter().GetValue()
	}
	before := count()
	if err := f.s.RequestEmailChange(f.ctx, id, "new@corp.vn"); err != nil {
		t.Fatalf("request must succeed: %v", err)
	}
	if got := count() - before; got != 1 {
		t.Errorf("counter moved by %v, want 1", got)
	}
	out := buf.String()
	for _, want := range []string{`"level":"WARN"`, `"op":"auth.email_change_notice"`, `"user_id":"` + id.String() + `"`, `"template":"auth.email_change_notice"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q lacks %q", out, want)
		}
	}
	if n := strings.Count(out, "best-effort step failed"); n != 1 {
		t.Errorf("%d warn lines, want 1", n)
	}
	tok := f.lastLinkToken()
	if tok == "" || strings.Contains(out, tok) || strings.Contains(out, "@corp.vn") {
		t.Errorf("address or token in the log (or no confirmation link sent): %q", out)
	}
}
