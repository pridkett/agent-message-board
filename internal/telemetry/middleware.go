package telemetry

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
	"go.opentelemetry.io/otel/trace"
)

// RouteUnmatched is the sentinel http.route value for requests that match no
// registered pattern (ADR 0015 D3: raw paths never become attributes).
const RouteUnmatched = "unmatched"

// Middleware wraps the server's root handler with the ADR 0014 HTTP stack,
// outermost first: request-ID assignment, otelhttp tracing (health probes
// filtered), then route-pattern resolution + access logging.
func Middleware(logger *slog.Logger, next http.Handler) http.Handler {
	inner := routeAndLog(logger, next)
	traced := otelhttp.NewHandler(inner, "coord-api",
		otelhttp.WithFilter(traceworthy),
	)
	return requestID(traced)
}

// traceworthy excludes high-frequency machine polling from tracing
// (ADR 0014 I-5): health probes and the web UI's periodic feed fragment
// poll (every few seconds per open browser tab, ADR 0013 D5). Full-page
// /ui/feed loads stay traced; filtered requests still reach the access log.
func traceworthy(r *http.Request) bool {
	switch r.URL.Path {
	case "/healthz", "/readyz":
		return false
	case "/ui/feed", "/ui/activity":
		return r.URL.Query().Get("fragment") == ""
	}
	return true
}

// requestID installs the per-request info holder and assigns a request ID,
// honoring a caller-supplied X-Request-Id when present and plausible.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 128 {
			id = uuid.NewString()
		}
		w.Header().Set("X-Request-Id", id)
		ctx := withRequestInfo(r.Context(), &requestInfo{requestID: id})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// routeAndLog runs inside otelhttp so that, after the mux chain has
// dispatched, it can read the matched route pattern and finish the span with
// a low-cardinality name, then emit the access log record. ServeMux assigns
// r.Pattern on this same *Request during dispatch (nested muxes overwrite it
// with the innermost, full pattern), which is why the pattern is read after
// next.ServeHTTP returns rather than before.
func routeAndLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK, ctx: r.Context()}
		next.ServeHTTP(sw, r)

		route := r.Pattern
		if route == "" {
			route = RouteUnmatched
		}
		if span := trace.SpanFromContext(r.Context()); span.IsRecording() {
			if r.Pattern != "" {
				span.SetName(route) // pattern already includes the method
			}
			span.SetAttributes(semconv.HTTPRoute(route))
		}
		labeler, _ := otelhttp.LabelerFromContext(r.Context())
		labeler.Add(semconv.HTTPRoute(route))

		logger.InfoContext(r.Context(), "http request",
			"method", r.Method,
			"route", route,
			"path", r.URL.Path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// statusWriter captures the response status and carries the request context
// so response helpers deep in handler code (which receive only the
// ResponseWriter) can reach the active span via a Context() assertion.
type statusWriter struct {
	http.ResponseWriter
	status int
	ctx    context.Context
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Context returns the request context active when the middleware dispatched.
func (w *statusWriter) Context() context.Context { return w.ctx }

// Unwrap supports http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
