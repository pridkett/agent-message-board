package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWithTraceparent(t *testing.T) {
	const valid = "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01"

	var gotTraceparent, gotTracestate string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTraceparent = r.Header.Get("traceparent")
		gotTracestate = r.Header.Get("tracestate")
	}))
	defer srv.Close()

	t.Run("forwards valid TRACEPARENT", func(t *testing.T) {
		gotTraceparent, gotTracestate = "", ""
		client := withTraceparent(srv.Client(), map[string]string{
			"TRACEPARENT": valid,
			"TRACESTATE":  "vendor=1",
		})
		if _, err := client.Get(srv.URL); err != nil {
			t.Fatalf("get: %v", err)
		}
		if gotTraceparent != valid {
			t.Fatalf("traceparent = %q, want %q", gotTraceparent, valid)
		}
		if gotTracestate != "vendor=1" {
			t.Fatalf("tracestate = %q", gotTracestate)
		}
	})

	t.Run("ignores unset and malformed values", func(t *testing.T) {
		for name, env := range map[string]map[string]string{
			"unset":     {},
			"malformed": {"TRACEPARENT": "not-a-traceparent"},
			"uppercase": {"TRACEPARENT": "00-0123456789ABCDEF0123456789ABCDEF-0123456789ABCDEF-01"},
		} {
			gotTraceparent = ""
			client := withTraceparent(srv.Client(), env)
			if _, err := client.Get(srv.URL); err != nil {
				t.Fatalf("%s: get: %v", name, err)
			}
			if gotTraceparent != "" {
				t.Fatalf("%s: traceparent forwarded: %q", name, gotTraceparent)
			}
		}
	})

	t.Run("does not mutate the original client", func(t *testing.T) {
		base := srv.Client()
		_ = withTraceparent(base, map[string]string{"TRACEPARENT": valid})
		if _, ok := base.Transport.(*traceparentTransport); ok {
			t.Fatal("original client transport replaced")
		}
	})
}
