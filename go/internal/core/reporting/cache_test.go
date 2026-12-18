package reporting

import (
	"strconv"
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
