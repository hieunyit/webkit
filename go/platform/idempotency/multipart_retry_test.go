package idempotency

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// TestR_3_MultipartRetryWithNewBoundary: the same upload retried with a new multipart boundary (what a browser does
// on every send) replays the stored response; a different file under the same key is still idempotency_key_reused.
func TestR_3_MultipartRetryWithNewBoundary(t *testing.T) {
	store := NewMemoryStore()
	calls := 0
	h := Middleware(store)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"id":"a1"}`))
	}))
	actor := module.Actor{SubjectType: "user", ID: uuid.New()}
	key := uuid.NewString()
	send := func(data string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf) // a random boundary each time
		fw, _ := mw.CreateFormFile("file", "a.txt")
		_, _ = fw.Write([]byte(data))
		_ = mw.Close()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/items/1/files", &buf)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set(HeaderKey, key)
		r = r.WithContext(module.WithActor(r.Context(), actor))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := send("hello"); w.Code != 201 {
		t.Fatalf("first: %d", w.Code)
	}
	w := send("hello")
	if w.Code != 201 || w.Header().Get(HeaderReplay) != "true" || calls != 1 {
		t.Fatalf("retry with a new boundary: %d replay=%q calls=%d", w.Code, w.Header().Get(HeaderReplay), calls)
	}
	if w := send("other bytes"); w.Code != 422 {
		t.Fatalf("other file under the same key: %d", w.Code)
	}
}
