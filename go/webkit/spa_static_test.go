package webkit

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPRF04_PrecompressedStatic: index.html and /assets/* are served from their build-time variants by Accept-Encoding.
func TestPRF04_PrecompressedStatic(t *testing.T) {
	dir := t.TempDir()
	js := strings.Repeat("console.log('x');", 64)
	gz := func(s string) string {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", "<!doctype html>INDEX")
	write("index.html.gz", gz("<!doctype html>INDEX"))
	write("assets/app.js", js)
	write("assets/app.js.gz", gz(js))
	write("assets/app.js.br", "BROTLI") // opaque to the server
	write("assets/plain.css", "body{}")
	write("assets/stale.js", js)
	write("assets/stale.js.gz", gz("old"))
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "assets/stale.js.gz"), past, past); err != nil {
		t.Fatal(err)
	}
	write("favicon.svg", "<svg/>")
	write("favicon.svg.gz", gz("<svg/>"))

	h := spaHandler(dir)
	do := func(method, target string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	plain := func(w *httptest.ResponseRecorder) string {
		if w.Header().Get("Content-Encoding") != "gzip" {
			return w.Body.String()
		}
		zr, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		out, err := io.ReadAll(zr)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}

	const jsType = "text/javascript; charset=utf-8"
	for _, c := range []struct{ name, path, accept, encoding, ctype, body string }{
		{"gzip", "/assets/app.js", "gzip", "gzip", jsType, js},
		{"br preferred", "/assets/app.js", "gzip, deflate, br", "br", jsType, "BROTLI"},
		{"br refused", "/assets/app.js", "br;q=0, gzip", "gzip", jsType, js},
		{"wildcard", "/assets/app.js", "*", "br", jsType, "BROTLI"},
		{"no header", "/assets/app.js", "", "", jsType, js},
		{"unknown coding", "/assets/app.js", "zstd", "", jsType, js},
		{"no variant", "/assets/plain.css", "gzip, br", "", "text/css; charset=utf-8", "body{}"},
		{"stale variant", "/assets/stale.js", "gzip", "", jsType, js},
		{"index", "/", "gzip", "gzip", "text/html; charset=utf-8", "<!doctype html>INDEX"},
		{"client route", "/resources/42", "gzip", "gzip", "text/html; charset=utf-8", "<!doctype html>INDEX"},
		{"outside assets", "/favicon.svg", "gzip", "", "image/svg+xml", "<svg/>"},
	} {
		w := do(http.MethodGet, c.path, map[string]string{"Accept-Encoding": c.accept})
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d", c.name, w.Code)
			continue
		}
		if got := w.Header().Get("Content-Encoding"); got != c.encoding {
			t.Errorf("%s: Content-Encoding %q want %q", c.name, got, c.encoding)
		}
		if got := w.Header().Get("Content-Type"); got != c.ctype {
			t.Errorf("%s: Content-Type %q want %q", c.name, got, c.ctype)
		}
		if c.name != "outside assets" && w.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("%s: Vary %q", c.name, w.Header().Get("Vary"))
		}
		if got := plain(w); got != c.body {
			t.Errorf("%s: body %q", c.name, got)
		}
	}

	// Range is ignored on a compressed variant and honoured on the plain file.
	w := do(http.MethodGet, "/assets/app.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-3"})
	if w.Code != http.StatusOK || plain(w) != js {
		t.Errorf("range on variant: %d", w.Code)
	}
	if w = do(http.MethodGet, "/assets/app.js", map[string]string{"Range": "bytes=0-3"}); w.Code != http.StatusPartialContent || w.Body.String() != js[:4] {
		t.Errorf("range on plain: %d %q", w.Code, w.Body.String())
	}
	// Every variant carries the source's Last-Modified and keeps the immutable cache policy.
	a := do(http.MethodGet, "/assets/app.js", nil)
	b := do(http.MethodGet, "/assets/app.js", map[string]string{"Accept-Encoding": "br"})
	if lm := a.Header().Get("Last-Modified"); lm == "" || lm != b.Header().Get("Last-Modified") {
		t.Errorf("Last-Modified differs: %q %q", lm, b.Header().Get("Last-Modified"))
	}
	if got := b.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control %q", got)
	}
	w = do(http.MethodGet, "/assets/app.js", map[string]string{"Accept-Encoding": "br", "If-Modified-Since": b.Header().Get("Last-Modified")})
	if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("conditional request: %d", w.Code)
	}
	// The API namespace is never compressed here.
	w = do(http.MethodGet, "/api/v1/users", map[string]string{"Accept-Encoding": "gzip"})
	if w.Code != http.StatusNotFound || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("api: %d %q", w.Code, w.Header().Get("Content-Encoding"))
	}
}
