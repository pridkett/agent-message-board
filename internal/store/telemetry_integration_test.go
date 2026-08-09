//go:build integration

package store_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// TestQueryTracing verifies that the pool installed by Connect produces
// otelpgx spans for real queries (ADR 0014 D5) and that no span attribute
// carries a token prefix (ADR 0014 D8).
func TestQueryTracing(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(prev)
		_ = tp.Shutdown(context.Background())
	})

	// Connect after the provider is installed: otelpgx captures the global
	// tracer provider when the tracer is constructed.
	s := testStore(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// otelpgx records query spans only under a recording parent (as in
	// production, where the otelhttp request span is the parent).
	ctx, parent := tp.Tracer("test").Start(ctx, "parent")
	var one int
	if err := s.Pool.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil {
		t.Fatalf("query: %v", err)
	}
	parent.End()

	spans := exporter.GetSpans()
	if len(spans) == 0 {
		t.Fatal("no spans recorded for pool query")
	}
	// Plaintext tokens are coord_ + >=32 chars of base64url (ADR 0004); the
	// database name legitimately contains the bare prefix (coord_test), so
	// match the token shape rather than the prefix alone.
	tokenShape := regexp.MustCompile(`coord_[A-Za-z0-9_-]{32,}`)
	found := false
	for _, span := range spans {
		for _, attr := range span.Attributes {
			if tokenShape.MatchString(attr.Value.AsString()) {
				t.Fatalf("token-shaped value in span attribute %s of span %q", attr.Key, span.Name)
			}
			if attr.Key == "db.query.text" || attr.Key == "db.statement" {
				if strings.Contains(attr.Value.AsString(), "SELECT 1") {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("no span carries the executed statement; spans: %v", spanNames(spans))
	}
}

func spanNames(spans tracetest.SpanStubs) []string {
	names := make([]string, len(spans))
	for i, s := range spans {
		names[i] = s.Name
	}
	return names
}
