package webkit

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// precompressed lists the build-time variants web/scripts/precompress.mjs writes next to a static file, best first.
// Only static files are served compressed; API responses never are (docs/adr/ADR-response-compression.md).
var precompressed = []struct{ encoding, suffix string }{{"br", ".br"}, {"gzip", ".gz"}}

// servePrecompressed writes the variant of the static file name (a cleaned absolute path below root) that the client
// accepts and reports whether it did. Otherwise the caller serves the file as is; only Vary has been set then.
// Variants are used only while the source still has the SHA-256 the build recorded in name+".sha256", so a file edited or
// replaced after the build is not shadowed by stale bytes, whatever its timestamps say. Ranges are not offered on a variant.
func servePrecompressed(w http.ResponseWriter, r *http.Request, root http.FileSystem, sums *sourceSums, name string) bool {
	w.Header().Add("Vary", "Accept-Encoding")
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		return false // ServeContent would sniff the compressed bytes
	}
	src, err := root.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = src.Close() }()
	orig, err := src.Stat()
	if err != nil || orig.IsDir() || !matchesBuild(root, sums, name, src, orig) {
		return false
	}
	accept := strings.Join(r.Header.Values("Accept-Encoding"), ",")
	for _, v := range precompressed {
		if !acceptsEncoding(accept, v.encoding) {
			continue
		}
		f, err := root.Open(name + v.suffix)
		if err != nil {
			continue
		}
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			_ = f.Close()
			continue
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Encoding", v.encoding)
		r2 := r.Clone(r.Context())
		r2.Header.Del("Range")                                                       // a range of compressed bytes is useless to most clients: always the whole variant
		http.ServeContent(&variantWriter{w, st.Size()}, r2, name, orig.ModTime(), f) // the source's time: one validator
		_ = f.Close()
		return true
	}
	return false
}

// sourceSums remembers the SHA-256 of each source file, so it is hashed once per process and again only when its size or
// modification time changes (the built files do not change inside an image). One entry per path.
type sourceSums struct{ m sync.Map } // name -> sourceSum

type sourceSum struct {
	size    int64
	modTime time.Time
	hex     string
}

// onSourceHash lets tests count how often a source is hashed.
var onSourceHash = func(string) {}

func (c *sourceSums) of(name string, src io.Reader, st fs.FileInfo) (string, error) {
	if v, ok := c.m.Load(name); ok {
		if s := v.(sourceSum); s.size == st.Size() && s.modTime.Equal(st.ModTime()) {
			return s.hex, nil
		}
	}
	onSourceHash(name)
	h := sha256.New()
	if _, err := io.Copy(h, src); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	c.m.Store(name, sourceSum{st.Size(), st.ModTime(), sum})
	return sum, nil
}

// matchesBuild reports whether the source file is the one its variants were compressed from.
func matchesBuild(root http.FileSystem, sums *sourceSums, name string, src io.Reader, st fs.FileInfo) bool {
	f, err := root.Open(name + ".sha256")
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	want, err := io.ReadAll(io.LimitReader(f, 2*sha256.Size))
	if err != nil {
		return false
	}
	got, err := sums.of(name, src, st)
	return err == nil && got == string(want)
}

// variantWriter fixes the headers ServeContent decides on its own: it always advertises byte ranges and leaves out the
// length of an encoded body (which would then be chunked).
type variantWriter struct {
	http.ResponseWriter
	size int64
}

func (v *variantWriter) WriteHeader(status int) {
	v.Header().Set("Accept-Ranges", "none")
	if status == http.StatusOK {
		v.Header().Set("Content-Length", strconv.FormatInt(v.size, 10))
	}
	v.ResponseWriter.WriteHeader(status)
}

// acceptsEncoding reports whether Accept-Encoding allows the coding: listed (or covered by "*") with a non-zero q.
func acceptsEncoding(header, coding string) bool {
	wildcard := false
	for _, part := range strings.Split(header, ",") {
		token, params, _ := strings.Cut(part, ";")
		token = strings.TrimSpace(token)
		ok := true
		for _, param := range strings.Split(params, ";") {
			key, value, _ := strings.Cut(param, "=")
			if strings.EqualFold(strings.TrimSpace(key), "q") {
				f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				ok = ok && err == nil && f > 0
			}
		}
		switch {
		case strings.EqualFold(token, coding):
			return ok
		case token == "*":
			wildcard = ok
		}
	}
	return wildcard
}
