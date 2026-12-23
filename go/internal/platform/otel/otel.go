// Package otel configures OpenTelemetry tracing and HTTP span middleware (OPS-02).
package otel

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type Config struct {
	ServiceName    string
	ServiceVersion string
	Environment    string
	Enabled        bool
	OTLPEndpoint   string // e.g. "http://otel-collector:4318" or "otel-collector:4318"
}

// Setup installs the global OpenTelemetry TracerProvider and W3C propagator.
// When Enabled is false, a noop provider is installed with zero overhead.
func Setup(ctx context.Context, cfg Config) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	if !cfg.Enabled {
		otel.SetTracerProvider(noop.NewTracerProvider())
		return func(context.Context) error { return nil }, nil
	}

	var expOpts []otlptracehttp.Option
	if ep := strings.TrimSpace(cfg.OTLPEndpoint); ep != "" {
		if strings.HasPrefix(ep, "http://") {
			expOpts = append(expOpts, otlptracehttp.WithEndpointURL(ep), otlptracehttp.WithInsecure())
		} else if strings.HasPrefix(ep, "https://") {
			expOpts = append(expOpts, otlptracehttp.WithEndpointURL(ep))
		} else {
			expOpts = append(expOpts, otlptracehttp.WithEndpoint(ep))
		}
	}
	exp, err := otlptracehttp.New(ctx, expOpts...)
	if err != nil {
		return nil, err
	}
	svcName := cfg.ServiceName
	if svcName == "" {
		svcName = "webkit"
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(svcName),
			semconv.ServiceVersion(cfg.ServiceVersion),
			attribute.String("deployment.environment", cfg.Environment),
		),
	)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}

// redactedPathPrefix starts the paths whose rest is a credential: the presigned download token of
// GET /api/v1/files/{token} (core storage), which works for anyone who has it until it expires (COR-13).
const redactedPathPrefix = "/api/v1/files/"

// RedactPath returns p as access logs, panic logs and spans record it: the token after /api/v1/files/ is replaced by
// [redacted] (any letter case, since the token would leak whether or not the request matched a route). Other paths
// are returned unchanged.
func RedactPath(p string) string {
	if len(p) > len(redactedPathPrefix) && strings.EqualFold(p[:len(redactedPathPrefix)], redactedPathPrefix) {
		return p[:len(redactedPathPrefix)] + "[redacted]"
	}
	return p
}

// Middleware extracts W3C trace context, starts a server span named by route pattern, and records status.
func Middleware(serviceName string) func(http.Handler) http.Handler {
	if serviceName == "" {
		serviceName = "webkit"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			prop := otel.GetTextMapPropagator()
			ctx := prop.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
			tracer := otel.Tracer(serviceName)
			ctx, span := tracer.Start(ctx, r.Method,
				trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(
					semconv.HTTPRequestMethodKey.String(r.Method),
					semconv.URLPath(RedactPath(r.URL.Path)),
				),
			)
			defer span.End()

			sw := &statusCapture{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r.WithContext(ctx))

			if rc := chi.RouteContext(ctx); rc != nil {
				if p := rc.RoutePattern(); p != "" {
					span.SetName(r.Method + " " + p)
					span.SetAttributes(semconv.HTTPRoute(p))
				}
			}
			span.SetAttributes(semconv.HTTPResponseStatusCode(sw.status))
			if sw.status >= 500 {
				span.SetStatus(codes.Error, http.StatusText(sw.status))
			}
		})
	}
}

// TraceID returns the hex trace ID from ctx, or "" if no active trace.
func TraceID(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

type statusCapture struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusCapture) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusCapture) Write(p []byte) (int, error) {
	if !s.wroteHeader {
		s.wroteHeader = true
	}
	return s.ResponseWriter.Write(p)
}

func (s *statusCapture) Unwrap() http.ResponseWriter { return s.ResponseWriter }
