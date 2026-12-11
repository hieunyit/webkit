package webkit

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

func TestDBStatementTimeoutWired(t *testing.T) {
	url := os.Getenv("WEBKIT_TEST_DB")
	if url == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	cfg := &config.Config{}
	cfg.DB.URL, cfg.DB.MaxConns, cfg.DB.StatementTimeout = url, 3, 7*time.Second
	a := New(cfg)
	if err := a.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var got string
	if err := a.Pool().QueryRow(context.Background(), `SHOW statement_timeout`).Scan(&got); err != nil || got != "7s" {
		t.Fatalf("statement_timeout=%q err=%v", got, err)
	}
	if a.Pool().Config().MaxConns != 3 {
		t.Fatalf("max conns %d", a.Pool().Config().MaxConns)
	}
}

func TestPageSizeMaxWired(t *testing.T) {
	t.Cleanup(func() { pagination.SetMaxPageSize(pagination.MaxPageSize) })
	cfg := &config.Config{}
	cfg.Limits.PageSizeMax = 37
	New(cfg).applyLimits()
	if got := pagination.EffectiveMaxPageSize(); got != 37 {
		t.Fatalf("got %d", got)
	}
}
