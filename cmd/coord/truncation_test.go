package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A response whose declared Content-Length exceeds what the server actually
// writes before hanging up. io.ReadAll returns the partial bytes AND an error;
// the bug was that the error was discarded, so a truncated document was handed
// back under the real 2xx status.
func truncatingServer(t *testing.T, payload string, cut int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(payload[:cut]))
		// Hijack and close so the client sees the stream end early rather than
		// the test server helpfully completing the body for us.
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			return
		}
		_ = conn.(*net.TCPConn).SetLinger(0)
		_ = conn.Close()
	}))
}

// A truncated body must never be reported as success. Before the fix this
// returned status 200 with a partial document, so callers parsing JSON got an
// unmarshal error with exit code 0 and empty stderr — the worst combination for
// an automated client, which cannot tell a broken read from a real response.
func TestDoJSONRejectsTruncatedBody(t *testing.T) {
	full := `{"items":[{"id":"019ff11d-2e08-7182-b917-bd2798756573","body":"` + strings.Repeat("x", 4096) + `"}]}`
	server := truncatingServer(t, full, len(full)/2)
	defer server.Close()

	g := globals{Timeout: 5 * time.Second, Retries: 1}
	status, body, _ := doJSON(context.Background(), server.Client(), g, http.MethodGet, server.URL, "/api/v1/search", nil, nil, "token", "")

	if status >= 200 && status <= 299 {
		t.Fatalf("truncated body reported as success: status=%d body=%q", status, body)
	}
	// Whatever is returned must itself be parseable, so a caller never has to
	// distinguish "the CLI failed" from "the CLI emitted half a document".
	var parsed any
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("error payload is not valid JSON: %v (%q)", err, body)
	}
}

// The exit code must be non-zero too: the monitor agent treats exit 0 as
// "this output is trustworthy".
func TestTruncatedBodyProducesNonZeroExit(t *testing.T) {
	full := `{"items":[{"body":"` + strings.Repeat("y", 8192) + `"}]}`
	server := truncatingServer(t, full, 512)
	defer server.Close()

	var stdout, stderr strings.Builder
	g := globals{Timeout: 5 * time.Second, Retries: 1}
	status, body, replayed := doJSON(context.Background(), server.Client(), g, http.MethodGet, server.URL, "/api/v1/search", nil, nil, "token", "")
	code := handleHTTPResult(status, body, replayed, &stdout, &stderr, false)

	if code == 0 {
		t.Fatalf("truncated response exited 0; stdout=%q", stdout.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("truncated response wrote to stdout: %q", stdout.String())
	}
}

// A complete body still round-trips byte-for-byte, so the fix cannot have been
// achieved by rejecting large responses.
func TestDoJSONReadsLargeBodyCompletely(t *testing.T) {
	full := `{"items":[{"body":"` + strings.Repeat("z", 256*1024) + `"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(full))
	}))
	defer server.Close()

	g := globals{Timeout: 10 * time.Second, Retries: 1}
	status, body, _ := doJSON(context.Background(), server.Client(), g, http.MethodGet, server.URL, "/api/v1/search", nil, nil, "token", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if string(body) != full {
		t.Fatalf("body truncated: got %d bytes, want %d", len(body), len(full))
	}
	var parsed any
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("large body did not parse: %v", err)
	}
}
