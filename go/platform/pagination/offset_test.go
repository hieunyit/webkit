package pagination

import (
	"net/http/httptest"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// API-PAGE: every list shares one token helper: next_page_token chains to the end, tampering and a changed filter
// are 400, page_size is clamped to 200, total_size only with include_total.
func TestAPI_SlicePagination(t *testing.T) {
	items := make([]int, 7)
	for i := range items {
		items[i] = i
	}
	r := httptest.NewRequest("GET", "/x?page_size=3&include_total=true", nil)
	p1, err := Slice(r, "t", items, "f1")
	if err != nil || len(p1.Items) != 3 || p1.NextPageToken == "" || p1.TotalSize == nil || *p1.TotalSize != 7 {
		t.Fatalf("page1 %+v %v", p1, err)
	}
	r = httptest.NewRequest("GET", "/x?page_size=3&page_token="+p1.NextPageToken, nil)
	p2, _ := Slice(r, "t", items, "f1")
	if p2.Items[0] != 3 || p2.TotalSize != nil {
		t.Fatalf("page2 %+v", p2)
	}
	r = httptest.NewRequest("GET", "/x?page_size=3&page_token="+p2.NextPageToken, nil)
	p3, _ := Slice(r, "t", items, "f1")
	if len(p3.Items) != 1 || p3.NextPageToken != "" {
		t.Fatalf("last page %+v", p3)
	}
	for name, url := range map[string]string{
		"tampered":      "/x?page_token=" + p1.NextPageToken + "x",
		"other filter":  "/x?page_token=" + p1.NextPageToken,
		"garbage":       "/x?page_token=abc",
		"bad page_size": "/x?page_size=0",
		"other module":  "/x?page_token=" + p1.NextPageToken,
	} {
		mod, filter := "t", "f1"
		switch name {
		case "other filter":
			filter = "f2"
		case "other module":
			mod = "u"
		}
		if _, err := Slice(httptest.NewRequest("GET", url, nil), mod, items, filter); apierr.From(err).Status != 400 {
			t.Fatalf("%s: want 400, got %v", name, err)
		}
	}
	big := make([]int, 250)
	pg, _ := Slice(httptest.NewRequest("GET", "/x?page_size=999", nil), "t", big)
	if len(pg.Items) != 200 {
		t.Fatalf("clamp: %d", len(pg.Items))
	}
}
