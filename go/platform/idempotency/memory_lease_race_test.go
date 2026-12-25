package idempotency

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"
)

// Completing an expired lease races with a new request taking the key over: whichever wins, the new owner's record
// must never be overwritten by the old response.
func TestMemoryStoreCompletionCannotOverwriteATakeover(t *testing.T) {
	ctx := context.Background()
	t0 := time.Now()
	t1 := t0.Add(time.Hour)
	for i := 0; i < 20000; i++ {
		m := NewMemoryStore()
		if _, _, err := m.Begin(ctx, "c", "k", []byte("old"), t0, time.Minute); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var acquired bool
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_ = m.completeLease(ctx, "c", "k", t0, http.StatusOK, nil, []byte("old response"), t1.Add(time.Hour))
		}()
		go func() {
			defer wg.Done()
			<-start
			_, acquired, _ = m.Begin(ctx, "c", "k", []byte("new"), t1, time.Minute)
		}()
		close(start)
		wg.Wait()
		if rec := m.recs[memKey("c", "k")]; acquired && rec.Status != StatusInProgress {
			t.Fatalf("iteration %d: the new owner's record was completed with %q", i, rec.ResponseBody)
		}
	}
}
