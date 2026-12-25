package pagination

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A configured page_size_max below the default of 50 also bounds requests that omit page_size.
func TestOmittedPageSizeRespectsConfiguredMaximum(t *testing.T) {
	old := EffectiveMaxPageSize()
	t.Cleanup(func() { SetMaxPageSize(old) })
	key := []byte("k")
	parsers := map[string]func(*http.Request) (int, error){
		"ParseRequest": func(r *http.Request) (int, error) {
			p, err := ParseRequest(r, MaxPageSize)
			return p.PageSize, err
		},
		"OffsetParams": func(r *http.Request) (int, error) {
			n, _, _, err := OffsetParams(r, key, "f")
			return n, err
		},
		"KeysetParams": func(r *http.Request) (int, error) {
			n, _, _, err := KeysetParams(r, key, "f", 1)
			return n, err
		},
	}
	for name, parse := range parsers {
		for _, c := range []struct {
			max   int
			query string
			want  int
		}{
			{25, "", 25},
			{25, "?page_size=100", 25},
			{25, "?page_size=10", 10},
			{MaxPageSize, "", DefaultPageSize},
		} {
			SetMaxPageSize(c.max)
			got, err := parse(httptest.NewRequest("GET", "/x"+c.query, nil))
			if err != nil || got != c.want {
				t.Errorf("%s max=%d query=%q: got %d err=%v, want %d", name, c.max, c.query, got, err, c.want)
			}
		}
	}
	// the caller's own maximum bounds the default as well
	SetMaxPageSize(MaxPageSize)
	if p, err := ParseRequest(httptest.NewRequest("GET", "/x", nil), 20); err != nil || p.PageSize != 20 {
		t.Errorf("maxSize=20: got %d err=%v", p.PageSize, err)
	}
}
