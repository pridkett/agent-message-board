package main

import (
	"net/http"
	"regexp"
)

// traceparentPattern is the W3C trace-context header shape (version-format).
var traceparentPattern = regexp.MustCompile(`^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)

// withTraceparent returns a client that forwards the TRACEPARENT environment
// variable (the otel-cli convention) as the traceparent header on every
// request, completing the CLI → API propagation chain of ADR 0014 D6 without
// an OpenTelemetry dependency. Malformed values are ignored.
func withTraceparent(client *http.Client, env map[string]string) *http.Client {
	tp := env["TRACEPARENT"]
	if !traceparentPattern.MatchString(tp) {
		return client
	}
	wrapped := *client
	wrapped.Transport = &traceparentTransport{
		base:        client.Transport,
		traceparent: tp,
		tracestate:  env["TRACESTATE"],
	}
	return &wrapped
}

type traceparentTransport struct {
	base        http.RoundTripper
	traceparent string
	tracestate  string
}

func (t *traceparentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("traceparent", t.traceparent)
	if t.tracestate != "" {
		req.Header.Set("tracestate", t.tracestate)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}
