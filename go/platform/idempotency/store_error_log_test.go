package idempotency

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
)

// failingFinishStore acquires keys like MemoryStore but cannot record how the request ended.
type failingFinishStore struct{ Store }

func (failingFinishStore) Complete(context.Context, string, string, int, http.Header, []byte, time.Time) error {
	return errors.New("store unavailable")
}

func (failingFinishStore) Abort(context.Context, string, string) error {
	return errors.New("store unavailable")
}

// TestCR4_02_StoreFailuresAreLogged: a failed complete or abort leaves the key in progress, so it must be visible to
// the operator, without the key, the caller or the body in the log line.
func TestCR4_02_StoreFailuresAreLogged(t *testing.T) {
	for status, op := range map[int]string{
		http.StatusOK:                  "idempotency.complete",
		http.StatusInternalServerError: "idempotency.abort",
	} {
		var buf bytes.Buffer
		ctx := wklog.WithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, nil)))
		h := Middleware(failingFinishStore{NewMemoryStore()}, Options{CallerFn: testCaller})(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"v":"response-body"}`))
			}))
		key := uuid.NewString()
		r := httptest.NewRequest("POST", "/api/v1/things", strings.NewReader(`{}`)).WithContext(ctx)
		r.Header.Set(HeaderKey, key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: the response must not change, got %d", op, w.Code)
		}
		out := buf.String()
		if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "op="+op) {
			t.Fatalf("%s: not logged: %q", op, out)
		}
		for _, secret := range []string{key, "test:caller", "response-body"} {
			if strings.Contains(out, secret) {
				t.Fatalf("%s: log carries %q: %s", op, secret, out)
			}
		}
	}
}
