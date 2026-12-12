package metrics

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// TestN2_OPS08_DashboardSLOPanels: the Helm dashboard ships availability and latency SLO panels with error-budget
// burn (OPS-08), and every latency threshold it offers is a real bucket of webkit_http_request_duration_seconds.
func TestN2_OPS08_DashboardSLOPanels(t *testing.T) {
	b, err := os.ReadFile("../../../../deploy/helm/webkit/files/dashboard.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Templating struct {
			List []struct {
				Name  string `json:"name"`
				Query any    `json:"query"`
			} `json:"list"`
		} `json:"templating"`
		Panels []struct {
			Title   string `json:"title"`
			Targets []struct {
				Expr string `json:"expr"`
			} `json:"targets"`
		} `json:"panels"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	for _, v := range d.Templating.List {
		if s, ok := v.Query.(string); ok {
			vars[v.Name] = s
		}
	}
	if !strings.HasPrefix(vars["slo_availability"], "0.995") {
		t.Fatalf("slo_availability default must be the spec 99.5%%: %q", vars["slo_availability"])
	}
	var avail, latency, burn int
	for _, p := range d.Panels {
		for _, tg := range p.Targets {
			switch {
			case strings.Contains(tg.Expr, "$slo_availability"):
				avail++
			case strings.Contains(tg.Expr, `le="$slo_latency_le"`):
				latency++
			}
		}
		if strings.Contains(strings.ToLower(p.Title), "cháy ngân sách") {
			burn++
		}
	}
	if avail < 4 || latency < 4 || burn != 2 {
		t.Fatalf("SLO panels: availability exprs=%d latency exprs=%d burn panels=%d", avail, latency, burn)
	}

	c := New()
	h := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	rec := httptest.NewRecorder()
	c.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, le := range strings.Split(vars["slo_latency_le"], ",") {
		if !strings.Contains(rec.Body.String(), `le="`+le+`"`) {
			t.Errorf("latency threshold %s is not a histogram bucket", le)
		}
	}
}
