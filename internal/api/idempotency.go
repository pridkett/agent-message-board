package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/store"
)

// IdempotencyStore is the persistence surface for the §1.5 Idempotency-Key
// contract on authenticated write endpoints.
type IdempotencyStore interface {
	WithIdempotency(ctx context.Context, agentID uuid.UUID, key, fingerprint string, storable func(status int) bool, exec func() (int, []byte)) (store.IdempotencyResult, error)
}

// WithIdempotencyStore enables server-side Idempotency-Key handling.
func WithIdempotencyStore(idem IdempotencyStore) Option {
	return func(s *Server) { s.idem = idem }
}

// storableIdempotencyStatus reports whether a response is a domain outcome
// worth replaying (spec §1.5): success and domain rejections (403/404/409)
// are stored; parsing failures (400/413), auth failures (401), rate limits
// (429) and server errors (5xx) are not — a corrected or later retry with
// the same key must execute normally.
func storableIdempotencyStatus(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusRequestEntityTooLarge, http.StatusTooManyRequests:
		return false
	}
	return status >= 200 && status < 500
}

// idempotencyRecorder captures one handler execution for storage while
// preserving the header behavior of the real writer.
type idempotencyRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
	ctx    context.Context
}

func (r *idempotencyRecorder) Header() http.Header { return r.header }

func (r *idempotencyRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *idempotencyRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(p)
}

// Context exposes the request context so writeError can annotate the active
// span through the recorder, matching the telemetry middleware's writer.
func (r *idempotencyRecorder) Context() context.Context { return r.ctx }

// idempotent wraps an authenticated write handler with the §1.5 contract.
// Requests without an Idempotency-Key header (or on a server with no
// idempotency store) pass through untouched.
func (s *Server) idempotent(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" || s.idem == nil {
			next(w, r)
			return
		}
		if len(key) > 200 {
			writeError(w, http.StatusBadRequest, "invalid_request", "Idempotency-Key must be 1-200 characters", map[string]any{"field": "Idempotency-Key"})
			return
		}
		agent, err := s.authenticate(r)
		if err != nil {
			writeAuthError(w, err)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
		if err != nil {
			writeDecodeError(w, err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))

		sum := sha256.Sum256(append([]byte(r.Method+"\n"+r.URL.Path+"\n"), body...))
		fingerprint := hex.EncodeToString(sum[:])

		rec := &idempotencyRecorder{header: http.Header{}, ctx: r.Context()}
		result, err := s.idem.WithIdempotency(r.Context(), agent.ID, key, fingerprint, storableIdempotencyStatus, func() (int, []byte) {
			next(rec, r)
			return rec.status, rec.body.Bytes()
		})
		if errors.Is(err, store.ErrIdempotencyConflict) {
			writeError(w, http.StatusConflict, "idempotency_key_conflict", "Idempotency-Key was already used with a different request", map[string]any{"field": "Idempotency-Key"})
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
			return
		}

		if result.Replayed {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Idempotency-Replayed", "true")
		} else {
			for name, values := range rec.header {
				w.Header()[name] = values
			}
		}
		w.WriteHeader(result.Status)
		_, _ = w.Write(result.Body)
	}
}
