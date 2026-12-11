package otel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	gootel "go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestOPS02_SetupDisabledAndSpanMiddleware(t *testing.T) {
	shutdown, err := Setup(context.Background(), Config{Enabled: false})
	if err != nil {
		t.Fatalf("Setup disabled failed: %v", err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}

	// Install in-memory span recorder to verify HTTP span name uses route pattern.
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	gootel.SetTracerProvider(tp)
	defer func() { _ = tp.Shutdown(context.Background()) }()

	r := chi.NewRouter()
	r.Use(Middleware("webkit-test"))
	var gotTraceID string
	r.Get("/api/v1/items/{id}", func(w http.ResponseWriter, req *http.Request) {
		gotTraceID = TraceID(req.Context())
		w.WriteHeader(http.StatusOK)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/items/12345", nil))
	if w.Code != 200 || gotTraceID == "" {
		t.Fatalf("code=%d traceID=%q", w.Code, gotTraceID)
	}
	spans := rec.Ended()
	if len(spans) != 1 || spans[0].Name() != "GET /api/v1/items/{id}" {
		t.Fatalf("unexpected spans: %v", spans)
	}
}
