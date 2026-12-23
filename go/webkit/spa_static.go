package webkit

import (
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// precompressed lists the build-time variants web/scripts/precompress.mjs writes next to a static file, best first.
// Only static files are served compressed; API responses never are (docs/adr/ADR-response-compression.md).
var precompressed = []struct{ encoding, suffix string }{{"br", ".br"}, {"gzip", ".gz"}}

// servePrecompressed writes the variant of the static file name (a cleaned absolute path below root) that the client
// accepts and reports whether it did. Otherwise the caller serves the file as is; only Vary has been set then.
// A variant older than its source is ignored, so a file edited after the build is not shadowed by stale bytes.
func servePrecompressed(w http.ResponseWriter, r *http.Request, root http.FileSystem, name string) bool {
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
	if err != nil || orig.IsDir() {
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
		if err != nil || st.IsDir() || st.ModTime().Before(orig.ModTime()) {
			_ = f.Close()
			continue
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Encoding", v.encoding)
		r2 := r.Clone(r.Context())
		r2.Header.Del("Range")                            // a range of compressed bytes is useless to most clients: always the whole variant
		http.ServeContent(w, r2, name, orig.ModTime(), f) // the source's time: the same validator for every variant
		_ = f.Close()
		return true
	}
	return false
}

// acceptsEncoding reports whether Accept-Encoding allows the coding: listed (or covered by "*") with a non-zero q.
func acceptsEncoding(header, coding string) bool {
	wildcard := false
	for _, part := range strings.Split(header, ",") {
		token, params, _ := strings.Cut(part, ";")
		token = strings.TrimSpace(token)
		ok := true
		if q, found := strings.CutPrefix(strings.TrimSpace(params), "q="); found {
			f, err := strconv.ParseFloat(q, 64)
			ok = err == nil && f > 0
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
