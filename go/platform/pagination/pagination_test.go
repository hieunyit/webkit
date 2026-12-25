package pagination

import (
	"net/http/httptest"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

func TestPLT02_ParseRequestClamping(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/items", nil)
	req, err := ParseRequest(r, 200)
	if err != nil || req.PageSize != 50 {
		t.Fatalf("default: %+v %v", req, err)
	}

	// page_size > 200 silently clamped to 200 (spec 4)
	r = httptest.NewRequest("GET", "/api/v1/items?page_size=999&include_total=true&fields=id,name&expand=owner", nil)
	req, err = ParseRequest(r, 200)
	if err != nil || req.PageSize != 200 || !req.IncludeTotal || len(req.Fields) != 2 || len(req.Expand) != 1 {
		t.Fatalf("clamped: %+v %v", req, err)
	}

	// negative / invalid -> 400
	r = httptest.NewRequest("GET", "/api/v1/items?page_size=0", nil)
	if _, err := ParseRequest(r, 200); apierr.From(err).Status != 400 {
		t.Fatalf("expected 400, got %v", err)
	}
}
