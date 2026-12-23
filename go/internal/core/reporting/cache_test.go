package reporting

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

type cacheClock struct{ now time.Time }

func (c *cacheClock) Now() time.Time { return c.now }

func TestCacheEvictsOneAndRefreshesInPlace(t *testing.T) {
	s := newService()
	c := &cacheClock{now: time.Now()}
	s.Clock = c
	s.cmu.Lock()
	defer s.cmu.Unlock()
	initial := &module.DatasetResult{}
	for i := range cacheMax {
		s.store(strconv.Itoa(i), initial)
	}
	c.now = c.now.Add(time.Second)
	latest := &module.DatasetResult{}
	s.store("0", latest)
	s.store("new", latest)
	if s.cached("1") != nil || s.cached("0") != latest || s.cached("new") != latest || s.cached("2") != initial {
		t.Fatal("only the oldest unrefreshed entry should be evicted")
	}
	if len(s.cache) != cacheMax || s.expiry.Len() != cacheMax {
		t.Fatal("cache and expiry queue must stay bounded")
	}
	c.now = c.now.Add(CacheTTL - time.Second)
	if s.cached("2") != nil || s.cached("0") != latest || s.expiry.Len() != cacheMax-1 {
		t.Fatal("expired lookup must unlink the right entry")
	}
}

// waitObserver signals that runCached reached the select for an in-flight fill.
type waitObserver struct {
	context.Context
	waiting chan struct{}
}

func (c waitObserver) Done() <-chan struct{} {
	close(c.waiting)
	return c.Context.Done()
}

func TestCacheCoalescesConcurrentMisses(t *testing.T) {
	s := newService()
	provider := &fakeProv{spec: spec("hr.cached", "hr:read")}
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	provider.fn = func(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
		if provider.calls.Load() == 1 {
			close(started)
		}
		<-release
		return &module.DatasetResult{Columns: provider.spec.Columns(q)}, nil
	}
	s.Authz = allow("hr:read")
	if err := s.register("hr", false, []module.DatasetProvider{provider}); err != nil {
		t.Fatal(err)
	}
	e, err := s.lookup(provider.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	q := module.DatasetQuery{GroupBy: []string{"kind"}}
	nq, err := e.spec.Normalize(q, s.now())
	if err != nil {
		t.Fatal(err)
	}
	ctx := actorCtx()
	leader := make(chan error, 1)
	go func() {
		_, err := s.Query(ctx, provider.spec.ID, q)
		leader <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("provider did not start")
	}
	waiting := make(chan struct{})
	follower := make(chan error, 1)
	go func() {
		_, err := s.runCached(waitObserver{Context: ctx, waiting: waiting}, e, nq, cacheKey(ctx, provider.spec.ID, nq))
		follower <- err
	}()
	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("second request did not wait for the cache fill")
	}
	unblock()
	for _, result := range []chan error{leader, follower} {
		select {
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("cache fill did not finish")
		}
	}
	if calls := provider.calls.Load(); calls != 1 {
		t.Fatalf("concurrent identical requests called the provider %d times, want 1", calls)
	}
}

// Review3: when the leader of a coalesced fill fails, every waiter of that fill gets the leader's real error at once;
// there are no serial retries that end in a generic "unavailable".
func TestCacheLeaderFailureSharedWithWaiters(t *testing.T) {
	s := newService()
	boom := errors.New("provider exploded")
	provider := &fakeProv{spec: spec("hr.failing", "hr:read")}
	started := make(chan struct{})
	release := make(chan struct{})
	provider.fn = func(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
		if provider.calls.Load() == 1 {
			close(started)
		}
		<-release
		return nil, boom
	}
	s.Authz = allow("hr:read")
	if err := s.register("hr", false, []module.DatasetProvider{provider}); err != nil {
		t.Fatal(err)
	}
	e, err := s.lookup(provider.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	nq, err := e.spec.Normalize(module.DatasetQuery{GroupBy: []string{"kind"}}, s.now())
	if err != nil {
		t.Fatal(err)
	}
	ctx := actorCtx()
	key := cacheKey(ctx, provider.spec.ID, nq)
	const waiters = 8
	errs := make(chan error, waiters+1)
	go func() {
		_, err := s.runCached(ctx, e, nq, key)
		errs <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("provider did not start")
	}
	for range waiters {
		obs := waitObserver{Context: ctx, waiting: make(chan struct{})}
		go func() {
			_, err := s.runCached(obs, e, nq, key)
			errs <- err
		}()
		select {
		case <-obs.waiting:
		case <-time.After(2 * time.Second):
			t.Fatal("request did not wait for the fill")
		}
	}
	close(release)
	for range waiters + 1 {
		select {
		case err := <-errs:
			if !errors.Is(err, boom) {
				t.Fatalf("got %v, want the leader's error", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("waiter did not get the leader's result promptly")
		}
	}
	if calls := provider.calls.Load(); calls != 1 {
		t.Fatalf("provider called %d times, want 1 (no serial retries)", calls)
	}
}
