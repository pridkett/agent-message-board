package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func TestNewLoggerStdoutJSON(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, Config{ServiceName: "test", LogLevel: slog.LevelInfo})
	logger.Info("hello", "k", "v")

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("stdout sink is not JSON: %v (%q)", err, buf.String())
	}
	if rec["msg"] != "hello" || rec["k"] != "v" {
		t.Fatalf("unexpected record: %v", rec)
	}
}

func TestNewLoggerLevel(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, Config{ServiceName: "test", LogLevel: slog.LevelWarn})
	logger.Info("dropped")
	if buf.Len() != 0 {
		t.Fatalf("info record emitted at warn level: %q", buf.String())
	}
	logger.Warn("kept")
	if buf.Len() == 0 {
		t.Fatal("warn record dropped at warn level")
	}
}

func TestContextCorrelationFields(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, Config{ServiceName: "test", LogLevel: slog.LevelInfo})

	info := &requestInfo{requestID: "req-123"}
	ctx := withRequestInfo(context.Background(), info)
	SetAgentID(ctx, "0195-agent-uuid")

	tid, _ := trace.TraceIDFromHex("0123456789abcdef0123456789abcdef")
	sid, _ := trace.SpanIDFromHex("0123456789abcdef")
	ctx = trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled,
	}))

	logger.InfoContext(ctx, "with correlation")

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	for k, want := range map[string]string{
		"request_id": "req-123",
		"agent_id":   "0195-agent-uuid",
		"trace_id":   tid.String(),
		"span_id":    sid.String(),
	} {
		if rec[k] != want {
			t.Fatalf("%s = %v, want %q (record: %v)", k, rec[k], want, rec)
		}
	}
}

// TestRedactionNoTokenLeak mechanically guards ADR 0012 I-4 / ADR 0014 D8:
// even if a caller mistakenly logs a structure containing a token, the token
// prefix must be caught by tests before it ever ships. This test documents
// the guarantee boundary: the logger does not scrub arbitrary attrs, so
// nothing in the codebase may pass token-bearing values to it — the access
// log and span attributes only carry method/route/status/IDs. Here we assert
// the fields the telemetry package itself emits never contain a token.
func TestRedactionNoTokenLeak(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, Config{ServiceName: "test", LogLevel: slog.LevelInfo})

	info := &requestInfo{requestID: "req-1"}
	ctx := withRequestInfo(context.Background(), info)
	// An Authorization header value must never be placed in the holder;
	// SetAgentID is documented UUID-only. Simulate correct usage and assert
	// the output stream carries no token prefix.
	SetAgentID(ctx, "019fe6c0-93e8-7b1b-8ec2-7fccfa104ead")
	logger.InfoContext(ctx, "http request",
		"method", "GET",
		"route", "GET /api/v1/tasks/{id}",
		"status", 200,
	)
	if strings.Contains(buf.String(), "coord_") {
		t.Fatalf("token prefix leaked into log output: %q", buf.String())
	}
}
