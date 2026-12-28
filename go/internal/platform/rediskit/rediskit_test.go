package rediskit

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
	// refused calls do not extend the window: ask until it has expired
	d, err := pods[1].Allow(ctx, "s", "k", 20, win)
	for deadline := time.Now().Add(10 * time.Second); err == nil && !d.Allowed && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
		d, err = pods[1].Allow(ctx, "s", "k", 20, win)
	}
	if err != nil || !d.Allowed || d.Remaining != 19 {
		t.Fatalf("new window: %+v %v", d, err)
	}
}

// A counter with no time left is an ended window: the next call starts a new one at 1, not on top of the old total.
// PTTL 0 (the last millisecond of a window) and -1 (no expiry) take the same branch; -1 can be set up exactly.
func TestRedis_LimitEndedWindowStartsAtOne(t *testing.T) {
	c := testClient(t, "wktest:"+uuid.NewString()+":")
	l, ctx := NewLimiter(c), context.Background()
	key := c.Key("rl", "s", "k")
	if err := c.rdb.Set(ctx, key, 20, 0).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.rdb.Del(context.Background(), key).Err() })
	d, err := l.Allow(ctx, "s", "k", 20, time.Minute)
	if err != nil || !d.Allowed || d.Remaining != 19 {
		t.Fatalf("ended window: %+v %v", d, err)
	}
	if ttl, err := c.rdb.PTTL(ctx, key).Result(); err != nil || ttl <= 0 || ttl > time.Minute {
		t.Fatalf("new window has no expiry: %v %v", ttl, err)
	}
	if n, err := l.Add(ctx, "bulk", "ended", 3, time.Minute); err != nil || n != 3 {
		t.Fatal(n, err)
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

// An empty stream answers at once: XREADGROUP without BLOCK. With BLOCK 0 (the go-redis zero value) every idle poll
// waited until the operation timeout and tripped the cooldown of the whole client (rate limits, principal cache).
func TestRedis_ReadJobOnEmptyStreamReturnsAtOnce(t *testing.T) {
	c := testClient(t, "wktest:jobs:"+uuid.NewString()+":")
	ctx := context.Background()
	if err := c.EnsureJobGroup(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	message, err := c.ReadJob(ctx, "worker-a")
	if err != nil || message != nil || time.Since(start) > 500*time.Millisecond || c.Failures() != 0 {
		t.Fatalf("empty stream: message %+v, err %v after %v, failures %d", message, err, time.Since(start), c.Failures())
	}
}

type replyErr string

func (e replyErr) Error() string { return string(e) }
func (replyErr) RedisError()     {}

// An error reply is an answer: no cooldown for the other operations. A server that cannot serve now is an outage.
func TestRedis_ErrorReplyIsNotAnOutage(t *testing.T) {
	c := &Client{timeout: time.Second, cooldown: time.Minute}
	err := c.do(context.Background(), "test", func(context.Context) error {
		return replyErr("NOPERM User webkit has no permissions to run the 'xadd' command")
	})
	if err == nil || errors.Is(err, ErrUnavailable) || c.Failures() != 0 {
		t.Fatalf("NOPERM: %v, failures %d", err, c.Failures())
	}
	if err := c.do(context.Background(), "test", func(context.Context) error { return nil }); err != nil {
		t.Fatalf("cooldown after an error reply: %v", err)
	}
	err = c.do(context.Background(), "test", func(context.Context) error { return replyErr("LOADING Redis is loading the dataset in memory") })
	if !errors.Is(err, ErrUnavailable) || c.Failures() != 1 {
		t.Fatalf("LOADING: %v, failures %d", err, c.Failures())
	}
}

// documentedACLs returns the ACL SETUSER line of guides/redis.md in each language.
func documentedACLs(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, lang := range []string{"en", "vi"} {
		b, err := os.ReadFile("../../../../docs/" + lang + "/guides/redis.md")
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if line = strings.TrimSpace(line); strings.HasPrefix(line, "ACL SETUSER ") {
				out[lang] = line
				break
			}
		}
		if out[lang] == "" {
			t.Fatalf("no ACL SETUSER line in docs/%s/guides/redis.md", lang)
		}
	}
	return out
}

// clientCommands maps the go-redis methods rediskit calls to the commands they send.
var clientCommands = map[string][]string{
	"XGroupCreateMkStream": {"xgroup|create"}, "XAdd": {"xadd"}, "XReadGroup": {"xreadgroup"}, "XAutoClaim": {"xautoclaim"},
	"MGet": {"mget"}, "Ping": {"ping"}, "Close": nil,
}

// Every command the app sends (go-redis calls of this package and redis.call of every Lua script) is in the documented
// ACL. A new command without a doc change fails here, not in production with NOPERM.
func TestRedis_DocumentedACLCoversEveryCommand(t *testing.T) {
	need := map[string]string{"evalsha": "Script.Run", "eval": "Script.Run (NOSCRIPT fallback)", "hello": "connection", "select": "connection (db in the URL)"}
	src, err := os.ReadFile("rediskit.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`c\.rdb\.([A-Z][A-Za-z]+)\(`).FindAllStringSubmatch(string(src), -1) {
		cmds, ok := clientCommands[m[1]]
		if !ok {
			t.Errorf("rediskit calls rdb.%s: add its command to clientCommands and to the ACL of guides/redis.md in both languages", m[1])
		}
		for _, c := range cmds {
			need[c] = "rdb." + m[1]
		}
	}
	call := regexp.MustCompile(`redis\.call\('([A-Za-z]+)'`)
	err = filepath.WalkDir("../../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			need[strings.ToLower(m[1])] = p
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(need) < 15 {
		t.Fatalf("found only %d commands: the scan is broken", len(need))
	}
	for lang, acl := range documentedACLs(t) {
		allowed := map[string]bool{}
		for _, f := range strings.Fields(acl) {
			if strings.HasPrefix(f, "+") {
				allowed[strings.ToLower(f[1:])] = true
			}
		}
		for cmd, where := range need {
			if !allowed[cmd] {
				t.Errorf("command %s (%s) is missing from the ACL of docs/%s/guides/redis.md", cmd, where, lang)
			}
		}
	}
}

// The documented ACL works end to end: a Redis user created from the guide's line runs the job stream and the limiter.
func TestRedis_DocumentedACLWorks(t *testing.T) {
	admin := testClient(t, "wktest:acladmin:")
	u, _ := url.Parse(os.Getenv("WEBKIT_TEST_REDIS"))
	name, pass, prefix := "wktest-acl-"+uuid.NewString()[:8], uuid.NewString(), "wktest:acl:"+uuid.NewString()+":"
	args := []any{}
	for _, f := range strings.Fields(documentedACLs(t)["en"])[2:] { // after ACL SETUSER
		switch {
		case f == "webkit":
			f = name
		case strings.HasPrefix(f, ">"):
			f = ">" + pass
		case strings.HasPrefix(f, "~"):
			f = "~" + prefix + "*"
		}
		args = append(args, f)
	}
	ctx := context.Background()
	if err := admin.rdb.Do(ctx, append([]any{"ACL", "SETUSER", name}, args[1:]...)...).Err(); err != nil {
		t.Skipf("cannot create an ACL user on the test Redis: %v", err)
	}
	t.Cleanup(func() { _ = admin.rdb.Do(context.Background(), "ACL", "DELUSER", name).Err() })
	u.User = url.UserPassword(name, pass)
	c, err := New(Options{URL: u.String(), Prefix: prefix, KeySecret: testSecret, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureJobGroup(ctx); err != nil {
		t.Fatal("xgroup:", err)
	}
	if err := c.PublishJob(ctx, uuid.NewString()); err != nil {
		t.Fatal("xadd:", err)
	}
	if _, _, err := c.ClaimPendingJob(ctx, "w", "0-0", time.Minute); err != nil {
		t.Fatal("xautoclaim:", err)
	}
	m, err := c.ReadJob(ctx, "w")
	if err != nil || m == nil {
		t.Fatal("xreadgroup:", m, err)
	}
	if err := c.AckJob(ctx, m.ID); err != nil {
		t.Fatal("xack/xdel:", err)
	}
	l := NewLimiter(c)
	if _, err := l.Allow(ctx, "s", "k", 5, time.Minute); err != nil {
		t.Fatal("limiter:", err)
	}
	if _, err := l.AddBatch(ctx, "s", []string{"a", "b"}, []int{1, 2}, time.Minute); err != nil {
		t.Fatal("limiter batch:", err)
	}
	if _, err := c.MGet(ctx, c.Plain("x")); err != nil {
		t.Fatal("mget:", err)
	}
	if c.Failures() != 0 {
		t.Fatalf("failures %d", c.Failures())
	}
}
