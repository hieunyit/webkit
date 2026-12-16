package rediskit

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var testSecret = []byte("0123456789abcdef")

// testClient returns a client on WEBKIT_TEST_REDIS (redis://localhost:6379/0) with its own key prefix.
func testClient(t *testing.T, prefix string) *Client {
	t.Helper()
	u := os.Getenv("WEBKIT_TEST_REDIS")
	if u == "" {
		t.Skip("WEBKIT_TEST_REDIS not set")
	}
	c, err := New(Options{URL: u, Prefix: prefix, KeySecret: testSecret, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestRedis_OptionsValidated(t *testing.T) {
	for _, o := range []Options{
		{URL: "", Prefix: "wk:"}, {URL: "http://:s3cret@h", Prefix: "wk:"}, {URL: "redis://:s3cret@h:1/x/y", Prefix: "wk:"},
		{URL: "redis://:s3cret@h:6379/0"},
		{URL: "redis://:s3cret@h:6379/0", Prefix: "wk:", RequireTLS: true},
		{URL: "rediss://:s3cret@h:6379/0?skip_verify=true", Prefix: "wk:", RequireTLS: true},
	} {
		o.KeySecret = testSecret
		if _, err := New(o); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%+v: err=%v", o, err)
		}
	}
	if _, err := New(Options{URL: "redis://h:6379/0", Prefix: "wk:", KeySecret: []byte("short")}); err == nil {
		t.Error("short key secret accepted")
	}
	if _, err := New(Options{URL: "rediss://:s3cret@h:6379/0", Prefix: "wk:", KeySecret: testSecret, RequireTLS: true}); err != nil {
		t.Error(err)
	}
}

func TestRedis_KeysHideTheirInputAndDoNotCollide(t *testing.T) {
	c := &Client{prefix: "wk:t:", secret: testSecret}
	if c.Key("rl", "x") == (&Client{prefix: "wk:t:", secret: []byte("another secret..")}).Key("rl", "x") {
		t.Fatal("the key does not depend on the secret")
	}
	k := c.Key("rl", "login", "203.0.113.9")
	if !strings.HasPrefix(k, "wk:t:rl:") || strings.Contains(k, "203.0.113.9") {
		t.Fatal(k)
	}
	if c.Key("rl", "a", "bc") == c.Key("rl", "ab", "c") {
		t.Fatal("parts must be length-prefixed")
	}
}

func TestRedis_JobStreamGroupPublishReadAndAck(t *testing.T) {
	c := testClient(t, "wktest:jobs:"+uuid.NewString()+":")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.EnsureJobGroup(ctx); err != nil {
		t.Fatal(err)
	}
	jobID := uuid.NewString()
	if err := c.PublishJob(ctx, jobID); err != nil {
		t.Fatal(err)
	}
	message, err := c.ReadJob(ctx, "worker-a")
	if err != nil || message == nil || message.JobID != jobID {
		t.Fatalf("stream message = %+v, err=%v", message, err)
	}
	if err := c.AckJob(ctx, message.ID); err != nil {
		t.Fatal(err)
	}
	message, _, err = c.ClaimPendingJob(ctx, "worker-b", "0-0", time.Millisecond)
	if err != nil || message != nil {
		t.Fatalf("acknowledged message remained pending: %+v, err=%v", message, err)
	}
}

// Two pods share one limit exactly, also under concurrency; the window expires and refused calls do not extend it.
func TestRedis_LimitSharedAcrossPods(t *testing.T) {
	prefix := "wktest:" + uuid.NewString() + ":"
	pods := []*Limiter{NewLimiter(testClient(t, prefix)), NewLimiter(testClient(t, prefix))}
	ctx, win := context.Background(), 1500*time.Millisecond
	var ok atomic.Int32
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := pods[i%2].Allow(ctx, "s", "k", 20, win)
			if err != nil {
				t.Error(err)
			} else if d.Allowed {
				ok.Add(1)
			} else if d.RetryAfterSeconds < 1 || d.Remaining != 0 {
				t.Errorf("refusal: %+v", d)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 20 {
		t.Fatalf("allowed %d, want 20", ok.Load())
	}
	if d, err := pods[0].Allow(ctx, "s", "other", 20, win); err != nil || !d.Allowed || d.Remaining != 19 {
		t.Fatalf("other key: %+v %v", d, err)
	}
	time.Sleep(win + 100*time.Millisecond)
	if d, err := pods[1].Allow(ctx, "s", "k", 20, win); err != nil || !d.Allowed || d.Remaining != 19 {
		t.Fatalf("new window: %+v %v", d, err)
	}
}

func TestRedis_CountersAddAndAlwaysExpire(t *testing.T) {
	c := testClient(t, "wktest:"+uuid.NewString()+":")
	l, ctx := NewLimiter(c), context.Background()
	if n, err := l.Add(ctx, "bulk", "a", 5, time.Minute); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	got, err := l.AddBatch(ctx, "bulk", []string{"a", "b", "a"}, []int{10, 7, 1}, time.Minute)
	if err != nil || len(got) != 3 || got[0] != 15 || got[1] != 7 || got[2] != 16 {
		t.Fatal(got, err)
	}
	for _, k := range []string{"a", "b"} {
		if ttl, err := c.rdb.PTTL(ctx, c.Key("rl", "bulk", k)).Result(); err != nil || ttl <= 0 || ttl > time.Minute {
			t.Fatalf("%s ttl=%v err=%v", k, ttl, err)
		}
	}
	if _, err := l.AddBatch(ctx, "bulk", []string{"a"}, nil, time.Minute); err == nil {
		t.Fatal("mismatched lengths accepted")
	}
}

// A full connection pool sends that call to the fallback, but does not turn Redis off for the others.
func TestRedis_BusyPoolIsNotAnOutage(t *testing.T) {
	c := &Client{timeout: time.Second, cooldown: time.Minute}
	err := c.do(context.Background(), "test", func(context.Context) error { return redis.ErrPoolTimeout })
	if !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := c.do(context.Background(), "test", func(context.Context) error { return nil }); err != nil {
		t.Fatalf("cooldown after a busy pool: %v", err)
	}
}

// An outage costs one timeout, then calls fail at once until the cooldown ends. A caller that gives up is not an outage.
func TestRedis_OutageFailsFast(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // accepts and never answers
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	c, err := New(Options{URL: "redis://" + ln.Addr().String() + "/0", Prefix: "wk:", KeySecret: testSecret, Timeout: 100 * time.Millisecond, Cooldown: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Ping(gone); err == nil || errors.Is(err, ErrUnavailable) || c.Failures() != 0 {
		t.Fatalf("cancelled caller: %v, failures %d", err, c.Failures())
	}
	l := NewLimiter(c)
	start := time.Now()
	if _, err := l.Allow(context.Background(), "s", "k", 1, time.Minute); !errors.Is(err, ErrUnavailable) || time.Since(start) > time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	start = time.Now()
	for range 100 {
		if _, err := l.Allow(context.Background(), "s", "k", 1, time.Minute); !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 50*time.Millisecond || c.Failures() != 1 {
		t.Fatalf("cooldown: %v, failures %d", d, c.Failures())
	}
}
