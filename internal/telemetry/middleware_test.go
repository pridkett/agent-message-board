package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
)

// withTestTracer installs an in-memory span exporter as the global tracer
// provider for the test's duration.
func withTestTracer(t *testing.T) *tracetest.InMemoryExporter {
	t.Helper()
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(prev)
		_ = tp.Shutdown(t.Context())
	})
	return exporter
}

func testStack(t *testing.T) (*tracetest.InMemoryExporter, *bytes.Buffer, http.Handler) {
	t.Helper()
	exporter := withTestTracer(t)
	var logBuf bytes.Buffer
	logger := NewLogger(&logBuf, Config{ServiceName: "test", LogLevel: 0})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /ui/feed", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return exporter, &logBuf, Middleware(logger, mux)
}

func TestMiddlewareSpanUsesRoutePattern(t *testing.T) {
	exporter, _, h := testStack(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0195aaaa-0000-7000-8000-000000000000", nil))

	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	span := spans[0]
	if span.Name != "GET /api/v1/tasks/{id}" {
		t.Fatalf("span name = %q, want route pattern", span.Name)
	}
	var route string
	for _, attr := range span.Attributes {
		if attr.Key == semconv.HTTPRouteKey {
			route = attr.Value.AsString()
		}
		if strings.Contains(attr.Value.AsString(), "coord_") {
			t.Fatalf("token prefix in span attribute %s", attr.Key)
		}
	}
	if route != "GET /api/v1/tasks/{id}" {
		t.Fatalf("http.route = %q, want route pattern (ADR 0014 I-3)", route)
	}
}

func TestMiddlewareHealthzProducesNoSpan(t *testing.T) {
	exporter, _, h := testStack(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if spans := exporter.GetSpans(); len(spans) != 0 {
		t.Fatalf("got %d spans for /healthz, want 0 (ADR 0014 I-5)", len(spans))
	}
}

func TestMiddlewareFeedFragmentPollProducesNoSpan(t *testing.T) {
	exporter, logBuf, h := testStack(t)

	// The periodic htmx poll (fragment=1) is filtered from tracing...
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ui/feed?tail=50&fragment=1", nil))
	if spans := exporter.GetSpans(); len(spans) != 0 {
		t.Fatalf("got %d spans for feed fragment poll, want 0 (ADR 0014 I-5)", len(spans))
	}
	// ...but still reaches the access log.
	if !strings.Contains(logBuf.String(), `"route":"GET /ui/feed"`) {
		t.Fatalf("fragment poll missing from access log: %s", logBuf.String())
	}

	// Full-page feed loads stay traced.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ui/feed?tail=50", nil))
	if spans := exporter.GetSpans(); len(spans) != 1 {
		t.Fatalf("got %d spans for full feed page, want 1", len(spans))
	}
}

func TestMiddlewareUnmatchedRouteSentinel(t *testing.T) {
	exporter, logBuf, h := testStack(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope/12345", nil))

	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	for _, attr := range spans[0].Attributes {
		if attr.Key == semconv.HTTPRouteKey && attr.Value.AsString() != RouteUnmatched {
			t.Fatalf("http.route = %q for unmatched path, want %q", attr.Value.AsString(), RouteUnmatched)
		}
	}
	if strings.Contains(spans[0].Name, "/nope") {
		t.Fatalf("raw path leaked into span name %q", spans[0].Name)
	}
	if !strings.Contains(logBuf.String(), `"route":"unmatched"`) {
		t.Fatalf("access log missing unmatched sentinel: %s", logBuf.String())
	}
}

func TestMiddlewareRequestID(t *testing.T) {
	_, logBuf, h := testStack(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0195aaaa-0000-7000-8000-000000000000", nil))
	generated := rec.Header().Get("X-Request-Id")
	if generated == "" {
		t.Fatal("no X-Request-Id assigned")
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0195aaaa-0000-7000-8000-000000000000", nil)
	req.Header.Set("X-Request-Id", "caller-supplied-id")
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Request-Id"); got != "caller-supplied-id" {
		t.Fatalf("X-Request-Id = %q, want caller-supplied value", got)
	}

	lines := strings.Split(strings.TrimSpace(logBuf.String()), "\n")
	var last map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("access log not JSON: %v", err)
	}
	if last["request_id"] != "caller-supplied-id" {
		t.Fatalf("access log request_id = %v", last["request_id"])
	}
	if last["trace_id"] == nil || last["trace_id"] == "" {
		t.Fatal("access log missing trace_id correlation")
	}
	for _, k := range []string{"method", "route", "status", "duration_ms"} {
		if _, ok := last[k]; !ok {
			t.Fatalf("access log missing %q: %v", k, last)
		}
	}
}

// TestStatusWriterExposesContext guards the assertion internal/api's
// writeError relies on to reach the active span from a bare ResponseWriter.
func TestStatusWriterExposesContext(t *testing.T) {
	_, _, _ = testStack(t) // installs/restores the global tracer provider

	var got bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", func(w http.ResponseWriter, r *http.Request) {
		if cc, ok := w.(interface{ Context() context.Context }); ok {
			got = cc.Context() != nil
		}
		w.WriteHeader(http.StatusOK)
	})
	h := Middleware(NewLogger(&bytes.Buffer{}, Config{}), mux)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	if !got {
		t.Fatal("handler ResponseWriter does not expose Context()")
	}
}
