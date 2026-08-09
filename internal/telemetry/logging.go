package telemetry

import (
	"context"
	"io"
	"log/slog"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/trace"
)

// NewLogger builds the server logger per ADR 0014 D4: a stdout JSON sink that
// always operates, plus an OTLP bridge sink when telemetry is enabled. Both
// sinks receive request_id/agent_id correlation fields; the stdout sink also
// gets trace_id/span_id (the OTLP bridge carries trace context natively).
func NewLogger(w io.Writer, cfg Config) *slog.Logger {
	stdout := slog.Handler(&contextHandler{
		inner:        slog.NewJSONHandler(w, &slog.HandlerOptions{Level: cfg.LogLevel}),
		withTraceIDs: true,
	})
	if !cfg.Enabled {
		return slog.New(stdout)
	}
	otlp := &contextHandler{inner: otelslog.NewHandler(cfg.ServiceName)}
	return slog.New(&fanoutHandler{handlers: []slog.Handler{stdout, otlp}})
}

// fanoutHandler duplicates records to every sink.
type fanoutHandler struct {
	handlers []slog.Handler
}

func (f *fanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range f.handlers {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (f *fanoutHandler) Handle(ctx context.Context, rec slog.Record) error {
	var firstErr error
	for _, h := range f.handlers {
		if !h.Enabled(ctx, rec.Level) {
			continue
		}
		if err := h.Handle(ctx, rec.Clone()); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (f *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Handler, len(f.handlers))
	for i, h := range f.handlers {
		next[i] = h.WithAttrs(attrs)
	}
	return &fanoutHandler{handlers: next}
}

func (f *fanoutHandler) WithGroup(name string) slog.Handler {
	next := make([]slog.Handler, len(f.handlers))
	for i, h := range f.handlers {
		next[i] = h.WithGroup(name)
	}
	return &fanoutHandler{handlers: next}
}

// contextHandler injects correlation fields from the request context into
// every record: request_id and agent_id from the middleware's holder, and
// (for the stdout sink) trace_id/span_id from the active span.
type contextHandler struct {
	inner        slog.Handler
	withTraceIDs bool
}

func (c *contextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return c.inner.Enabled(ctx, level)
}

func (c *contextHandler) Handle(ctx context.Context, rec slog.Record) error {
	if info := infoFromContext(ctx); info != nil {
		if info.requestID != "" {
			rec.AddAttrs(slog.String("request_id", info.requestID))
		}
		if info.agentID != "" {
			rec.AddAttrs(slog.String("agent_id", info.agentID))
		}
	}
	if c.withTraceIDs {
		if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
			rec.AddAttrs(
				slog.String("trace_id", sc.TraceID().String()),
				slog.String("span_id", sc.SpanID().String()),
			)
		}
	}
	return c.inner.Handle(ctx, rec)
}

func (c *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &contextHandler{inner: c.inner.WithAttrs(attrs), withTraceIDs: c.withTraceIDs}
}

func (c *contextHandler) WithGroup(name string) slog.Handler {
	return &contextHandler{inner: c.inner.WithGroup(name), withTraceIDs: c.withTraceIDs}
}
