package httpx

// PRF-08: JSON serialisation of the largest list page (MaxArrayLen rows).

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func BenchmarkJSON_List200(b *testing.B) {
	type row struct {
		ID        string    `json:"id"`
		Email     string    `json:"email"`
		Name      string    `json:"name"`
		Enabled   bool      `json:"enabled"`
		CreatedAt time.Time `json:"created_at"`
	}
	rows := make([]row, MaxArrayLen)
	for i := range rows {
		n := strconv.Itoa(i)
		rows[i] = row{ID: "0199f1b2-7c3a-7d10-9b1e-" + n, Email: "user" + n + "@example.com", Name: "Nguyễn Văn " + n,
			Enabled: true, CreatedAt: time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC)}
	}
	page := map[string]any{"items": rows, "next_page_token": "token"}
	b.ReportAllocs()
	for b.Loop() {
		JSON(httptest.NewRecorder(), http.StatusOK, page)
	}
}
