package webkit

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func t2Addr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

// EXTERNAL-7 4.3: after SIGTERM the app answers /readyz with 503 but keeps serving for server.shutdown_delay (endpoints
// and the ingress learn about it meanwhile); a request that outlives the HTTP budget is cut instead of keeping what it
// holds; a DB connection that never comes back does not hold Close.
func TestT_2_ShutdownDrainsThenCuts(t *testing.T) {
	cfg := loadT2Config(t, "app:\n  name: t2\n  base_url: http://localhost\n  deploy_env: dev\nserver:\n  shutdown_delay: 1s\n")
	cfg.HTTP.Addr = t2Addr(t)
	a := New(cfg)
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.pool = t2Pool(t)
	h1, p1 := httpShutdownTimeout, poolCloseTimeout
	httpShutdownTimeout, poolCloseTimeout = 500*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { httpShutdownTimeout, poolCloseTimeout = h1, p1 })

	cut := make(chan struct{})
	a.Mount("/readyz", a.readyz())
	a.Mount("/ping", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "pong") }))
	a.Mount("/stream", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
		close(cut)
	}))
	ctx, sigterm := context.WithCancel(context.Background())
	defer sigterm()
	served := make(chan error, 1)
	go func() { served <- a.Serve(ctx) }()

	get := func(path string) (int, error) {
		c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}} // a new connection, like a load balancer
		resp, err := c.Get("http://" + cfg.HTTP.Addr + path)
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}
	for i := 0; ; i++ {
		if _, err := get("/ping"); err == nil {
			break
		} else if i == 100 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, err := get("/readyz"); err != nil || code != http.StatusOK {
		t.Fatalf("readyz before shutdown: %d %v, want 200", code, err)
	}
	stream, err := http.Get("http://" + cfg.HTTP.Addr + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Body.Close() }()

	conn, err := a.pool.Acquire(context.Background()) // a query that never returns its connection
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	sigterm()
	time.Sleep(200 * time.Millisecond)
	if code, err := get("/readyz"); err != nil || code != http.StatusServiceUnavailable {
		t.Errorf("readyz during the delay: %d %v, want 503", code, err)
	}
	if code, err := get("/ping"); err != nil || code != http.StatusOK {
		t.Errorf("request during the delay: %d %v, want 200", code, err)
	}
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return")
	}
	if d := time.Since(start); d < time.Second {
		t.Errorf("stopped after %v, want at least the 1s delay", d)
	}
	select {
	case <-cut:
	case <-time.After(2 * time.Second):
		t.Error("the stream that outlived the budget still runs after Serve returned")
	}
	closed := make(chan struct{})
	go func() { a.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("Close waits forever for a connection in use")
	}
	conn.Release()
}
