package telemetry

import "context"

// requestInfo is a mutable holder installed in the request context by the
// middleware. Inner code (mux pattern resolution, authentication) fills it in
// so the outermost access logger can read values that were discovered after
// it dispatched — context values only flow downward, a shared holder flows
// back up.
type requestInfo struct {
	requestID string
	agentID   string
}

type requestInfoKey struct{}

func withRequestInfo(ctx context.Context, info *requestInfo) context.Context {
	return context.WithValue(ctx, requestInfoKey{}, info)
}

func infoFromContext(ctx context.Context) *requestInfo {
	info, _ := ctx.Value(requestInfoKey{}).(*requestInfo)
	return info
}

// RequestIDFromContext returns the request ID assigned by the middleware, or
// "" outside a request.
func RequestIDFromContext(ctx context.Context) string {
	if info := infoFromContext(ctx); info != nil {
		return info.requestID
	}
	return ""
}

// SetAgentID records the authenticated agent's UUID for the current request
// so the access log (and every log record in this request context) carries
// it. Per ADR 0012 I-4 / ADR 0014 D8 the value must be the UUID only.
func SetAgentID(ctx context.Context, agentID string) {
	if info := infoFromContext(ctx); info != nil {
		info.agentID = agentID
	}
}
