package longop

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

func TestLongOpAndBatchHelpers(t *testing.T) {
	w := httptest.NewRecorder()
	op := Operation{ID: uuid.New(), Kind: "export", Status: StatusPending, CreatedAt: time.Now().UTC()}
	Accepted(w, "/api/v1/exports/"+op.ID.String(), op)
	if w.Code != 202 || w.Header().Get("Location") == "" {
		t.Fatalf("expected 202 with Location, got %d %q", w.Code, w.Header().Get("Location"))
	}

	r := httptest.NewRequest("GET", "/api/v1/jobs/1", nil)
	r.Header.Set(HeaderBackgroundRequest, "true")
	if !IsBackgroundRequest(r) {
		t.Fatal("expected Background-Request=true")
	}

	wantPolls := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 10 * time.Second}
	for i, want := range wantPolls {
		if got := PollInterval(i); got != want {
			t.Fatalf("PollInterval(%d) = %v, want %v", i, got, want)
		}
	}

	if err := ValidateBatchSize(201); apierr.From(err).Status != 422 {
		t.Fatalf("expected 422 for batch > 200, got %v", err)
	}
	if err := ValidateBatchSize(200); err != nil {
		t.Fatalf("batch 200 should pass: %v", err)
	}
}
