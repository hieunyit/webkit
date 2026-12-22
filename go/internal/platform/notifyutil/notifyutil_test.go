package notifyutil_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/notifyutil"
	"github.com/hieunyit/webkit/go/module"
)

type nopNotifier struct{ called bool }

func (n *nopNotifier) Send(context.Context, pgx.Tx, module.Notification) error {
	n.called = true
	return nil
}

func TestSendBestEffortNilTxLogsAndReturns(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	nf := &nopNotifier{}
	notifyutil.SendBestEffort(context.Background(), log, nf, nil, module.Notification{Type: "x"})
	if nf.called {
		t.Fatal("notifier called without a transaction")
	}
	if !strings.Contains(buf.String(), "no transaction") {
		t.Fatalf("not logged: %q", buf.String())
	}
}
