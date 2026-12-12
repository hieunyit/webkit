package system

import (
	"bytes"
	"compress/gzip"
	_ "embed" // self-hosted Redoc bundle
	"html/template"
	"io"
	"net/http"
	"strings"

	"github.com/hieunyit/webkit/api"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// Pinned, self-hosted API reference viewer (MIT, see docsui/LICENSE.redoc). Re-vendor with tools/vendor-redoc.sh.
const redocVersion = "3.2.0"

//go:embed docsui/redoc-3.2.0.standalone.js.gz
var redocGz []byte

// DocsCSP is the Content-Security-Policy of the /api/docs HTML page. Scripts stay 'self' only (no inline script:
// Redoc boots itself from the <redoc spec-url> element); Redoc's CSS-in-JS needs inline styles, so style-src adds
// 'unsafe-inline' on this one authenticated page, and its search index runs in a blob: worker.
const DocsCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'"

var docsPage = template.Must(template.New("docs").Parse(`<!doctype html>
<html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.App}} API Reference</title>
<script type="module" src="{{.Asset}}"></script></head>
<body><redoc spec-url="{{.Spec}}" disable-telemetry="true"></redoc>
<noscript><p>{{.App}} API: <a href="{{.Spec}}">OpenAPI JSON</a> · <a href="{{.YAML}}">core OpenAPI YAML</a></p></noscript>
</body></html>`))

// DocsHandler serves the API reference (spec 8.9, X5). Mount it behind authentication; it answers:
//
//	GET /api/docs                     HTML page (Redoc, strict script CSP, see DocsCSP)
//	GET /api/docs?asset=redoc.js      the pinned, embedded Redoc bundle (also /api/docs/redoc-<ver>.standalone.js)
//	GET /api/docs?format=json         merged core+module OpenAPI (also /api/openapi.json, /api/docs/openapi.json)
//	GET /api/docs/core.openapi.yaml   the raw core spec
//
// The query forms let the page work when the host mounts only the exact /api/docs path. coreYAMLURL is the link
// to the raw core spec shown in <noscript> (default /api/docs/core.openapi.yaml).
func (m *Module) DocsHandler(coreYAMLURL string) http.Handler {
	if coreYAMLURL == "" {
		coreYAMLURL = "/api/docs/core.openapi.yaml"
	}
	assetURL := "/api/docs?asset=redoc-" + redocVersion + ".js"
	specURL := "/api/docs?format=json"
	var page bytes.Buffer
	_ = docsPage.Execute(&page, map[string]string{"App": m.Build.AppName, "Asset": assetURL, "Spec": specURL, "YAML": coreYAMLURL})
	html := page.Bytes()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			apierr.Write(w, r, apierr.MethodNotAllowed(http.MethodGet, http.MethodHead))
			return
		}
		p := strings.TrimSuffix(r.URL.Path, "/")
		q := r.URL.Query()
		switch {
		case q.Get("format") == "json" || strings.HasSuffix(p, "/openapi.json"):
			m.serveOpenAPI(w, r)
		case strings.HasSuffix(p, "/core.openapi.yaml"):
			w.Header().Set("Content-Type", "application/yaml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(api.CoreSpec)
		case q.Get("asset") != "" || strings.HasSuffix(p, ".standalone.js"):
			if a := q.Get("asset"); a != "" && a != "redoc-"+redocVersion+".js" && a != "redoc.js" {
				apierr.Write(w, r, apierr.NotFound())
				return
			}
			serveGzipAsset(w, r, redocGz, "text/javascript; charset=utf-8")
		case p == "/api/docs" || p == "":
			w.Header().Set("Content-Security-Policy", DocsCSP)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(html)
		default:
			apierr.Write(w, r, apierr.NotFound())
		}
	})
}

// OpenAPIJSON returns the merged core+module OpenAPI document (JSON) built at SetRegistry; before that, the core spec.
func (m *Module) OpenAPIJSON() ([]byte, error) {
	m.mu.RLock()
	spec := m.openapi
	m.mu.RUnlock()
	if spec != nil {
		return spec, nil
	}
	return MergeOpenAPI(api.CoreSpec, nil)
}

func (m *Module) serveOpenAPI(w http.ResponseWriter, r *http.Request) {
	spec, err := m.OpenAPIJSON()
	if err != nil {
		apierr.Write(w, r, apierr.Internal(err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(spec)
}

// serveGzipAsset writes a pre-gzipped embedded asset, decompressing for clients without gzip support.
func serveGzipAsset(w http.ResponseWriter, r *http.Request, gz []byte, ctype string) {
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Vary", "Accept-Encoding")
	h.Set("X-Content-Type-Options", "nosniff")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gz)
		return
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		apierr.Write(w, r, apierr.Internal(err))
		return
	}
	defer func() { _ = zr.Close() }()
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, zr) //nolint:gosec // G110: trusted embedded asset, not user input
}

// MergeModuleSpecs collects OpenAPIProvider modules (non-core) and merges them into the core spec.
func MergeModuleSpecs(mods []module.Module) ([]byte, error) {
	var specs []ModuleSpec
	for _, mod := range mods {
		if p, ok := mod.(OpenAPIProvider); ok {
			if b := p.OpenAPI(); len(b) > 0 {
				_, plugin := mod.(module.Plugin)
				specs = append(specs, ModuleSpec{Module: mod.Name(), Spec: b, Plugin: plugin})
			}
		}
	}
	return MergeOpenAPI(api.CoreSpec, specs)
}
