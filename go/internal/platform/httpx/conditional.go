package httpx

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"mime"
	"net/http"
	"strings"
)

// maxConditionalBody bounds the response ConditionalGET buffers to hash; a larger body is sent as is, without ETag.
const maxConditionalBody = 4 << 20

// ConditionalGET gives a GET route a validator and 304 Not Modified (spec 3.2/3.3, A34/A62) without touching the
// handler: a 200 application/json (or *+json) response is buffered, its ETag is the one the handler set (the version
// ETag "v12" of a single resource) or else a weak ETag over the body (W/"<sha256 prefix>"), and a request whose
// If-None-Match matches it (weak comparison, RFC 9110 13.1.2; "*" matches any) gets 304 with no body.
//
// Left alone (streamed through untouched): non-200 statuses (errors, a 304 the handler wrote itself via
// etag.CheckIfNoneMatch), non-JSON bodies (CSV, files), responses marked Cache-Control: no-store (secrets, session
// data: never revalidated from a cache), bodies over 4 MiB, and a handler that flushes. Streaming routes are not
// wrapped at all (the router skips them).
func ConditionalGET(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		cw := &condWriter{w: w}
		next.ServeHTTP(cw, r)
		cw.finish(r)
	})
}

type condWriter struct {
	w       http.ResponseWriter
	status  int
	started bool // WriteHeader (or the first Write) happened
	pass    bool // not eligible: everything goes straight to w
	buf     bytes.Buffer
}

func (c *condWriter) Header() http.Header { return c.w.Header() }

// Unwrap lets http.ResponseController reach the underlying writer (write deadlines).
func (c *condWriter) Unwrap() http.ResponseWriter { return c.w }

func (c *condWriter) WriteHeader(code int) {
	if c.started {
		return
	}
	if code >= 100 && code < 200 { // informational: forward, the final status is still to come
		c.w.WriteHeader(code)
		return
	}
	c.started, c.status = true, code
	if !c.eligible() {
		c.pass = true
		c.w.WriteHeader(code)
	}
}

func (c *condWriter) Write(b []byte) (int, error) {
	if !c.started {
		c.WriteHeader(http.StatusOK)
	}
	if c.pass {
		return c.w.Write(b)
	}
	if c.buf.Len()+len(b) > maxConditionalBody {
		c.release()
		return c.w.Write(b)
	}
	return c.buf.Write(b)
}

// Flush gives up on the ETag: the handler wants bytes on the wire now.
func (c *condWriter) Flush() {
	if !c.started {
		c.WriteHeader(http.StatusOK)
	}
	c.release()
	if f, ok := c.w.(http.Flusher); ok {
		f.Flush()
	}
}

// release switches to pass-through, sending the status and what was buffered so far.
func (c *condWriter) release() {
	if c.pass {
		return
	}
	c.pass = true
	c.w.WriteHeader(c.status)
	if c.buf.Len() > 0 {
		_, _ = c.w.Write(c.buf.Bytes())
		c.buf.Reset()
	}
}

func (c *condWriter) eligible() bool {
	if c.status != http.StatusOK {
		return false
	}
	h := c.w.Header()
	if strings.Contains(strings.ToLower(h.Get("Cache-Control")), "no-store") {
		return false
	}
	mt, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
}

func (c *condWriter) finish(r *http.Request) {
	if !c.started || c.pass {
		return
	}
	h := c.w.Header()
	tag := h.Get("ETag")
	if tag == "" {
		sum := sha256.Sum256(c.buf.Bytes())
		tag = `W/"` + base64.RawURLEncoding.EncodeToString(sum[:16]) + `"`
		h.Set("ETag", tag)
	}
	if NoneMatch(r.Header.Get("If-None-Match"), tag) {
		h.Del("Content-Type")
		h.Del("Content-Length")
		c.w.WriteHeader(http.StatusNotModified)
		return
	}
	c.w.WriteHeader(http.StatusOK)
	_, _ = c.w.Write(c.buf.Bytes())
}

// NoneMatch reports whether an If-None-Match header value matches tag under the weak comparison of RFC 9110
// (W/ prefixes ignored on both sides; "*" matches).
func NoneMatch(header, tag string) bool {
	header = strings.TrimSpace(header)
	if header == "" || tag == "" {
		return false
	}
	if header == "*" {
		return true
	}
	want := strings.TrimPrefix(strings.TrimSpace(tag), "W/")
	for _, part := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(part), "W/") == want {
			return true
		}
	}
	return false
}
