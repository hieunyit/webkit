package webkit

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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
	sum := func(name, source string) {
		h := sha256.Sum256([]byte(source))
		write(name+".sha256", hex.EncodeToString(h[:]))
	}
	write("index.html", "<!doctype html>INDEX")
	sum("index.html", "<!doctype html>INDEX")
	sum("assets/app.js", js)
	write("index.html.gz", gz("<!doctype html>INDEX"))
	write("assets/app.js", js)
	write("assets/app.js.gz", gz(js))
	write("assets/app.js.br", "BROTLI") // opaque to the server
	write("assets/plain.css", "body{}")
	// Stale: the source was replaced after the build, same size, and the variant is the newer file.
	edited := strings.Replace(js, "x", "y", 1)
	write("assets/stale.js", edited)
	write("assets/stale.js.gz", gz(js))
	sum("assets/stale.js", js)
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "assets/stale.js.gz"), future, future); err != nil {
		t.Fatal(err)
	}
	write("assets/unrecorded.js", js) // no .sha256: nothing proves the variant belongs to it
	write("assets/unrecorded.js.gz", gz(js))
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
		{"stale variant", "/assets/stale.js", "gzip", "", jsType, edited},
		{"unrecorded variant", "/assets/unrecorded.js", "gzip", "", jsType, js},
		{"q=0 after another parameter", "/assets/app.js", "br;x=1;q=0, gzip", "gzip", jsType, js},
		{"upper-case Q", "/assets/app.js", "br; Q=0 , gzip;q=0.5", "gzip", jsType, js},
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

	// A variant has a length and offers no ranges.
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		v := do(method, "/assets/app.js", map[string]string{"Accept-Encoding": "gzip"})
		if got := v.Header().Get("Accept-Ranges"); got != "none" {
			t.Errorf("%s variant: Accept-Ranges %q", method, got)
		}
		if got := v.Header().Get("Content-Length"); got != strconv.Itoa(len(gz(js))) {
			t.Errorf("%s variant: Content-Length %q", method, got)
		}
	}
	// A source is hashed once, and again only after its size or modification time changes.
	hashed := 0
	onSourceHash = func(string) { hashed++ }
	t.Cleanup(func() { onSourceHash = func(string) {} })
	h = spaHandler(dir) // a fresh cache
	get := func() string {
		return do(http.MethodGet, "/assets/app.js", map[string]string{"Accept-Encoding": "gzip"}).Header().Get("Content-Encoding")
	}
	if first, second := get(), get(); first != "gzip" || second != "gzip" || hashed != 1 {
		t.Errorf("cached: %q %q, hashed %d times", first, second, hashed)
	}
	write("assets/app.js", strings.Replace(js, "x", "y", 1)) // same size, new time
	later := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "assets/app.js"), later, later); err != nil {
		t.Fatal(err)
	}
	if first, second := get(), get(); first != "" || second != "" || hashed != 2 {
		t.Errorf("after an edit: %q %q, hashed %d times", first, second, hashed)
	}
	write("assets/app.js", js)

	// The variants and their neighbours are not addressable by name.
	for _, p := range []string{"/assets/app.js.gz", "/assets/app.js.br", "/index.html.gz", "/favicon.svg.gz", "/missing.br", "/assets/app.js.gz/"} {
		if got := do(http.MethodGet, p, map[string]string{"Accept-Encoding": "gzip"}); got.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", p, got.Code)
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
