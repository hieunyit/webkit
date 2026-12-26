package idempotency_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/hieunyit/webkit/go/platform/idempotency"
)

func ExampleMiddleware() {
	calls := 0
	h := idempotency.Middleware(idempotency.NewMemoryStore(), idempotency.Options{
		// The default caller is the actor in the context; anonymous requests are not deduplicated.
		CallerFn: func(*http.Request) string { return "user:1" },
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
	}))

	do := func(body string) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/items", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(idempotency.HeaderKey, "0190f5a0-0000-7000-8000-000000000001")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		fmt.Println(w.Code, w.Header().Get(idempotency.HeaderReplay), calls)
	}
	do(`{"name":"a"}`)
	do(`{"name":"a"}`) // replayed, handler not run
	do(`{"name":"b"}`) // same key, other body
	// Output:
	// 201  1
	// 201 true 1
	// 422  1
}
