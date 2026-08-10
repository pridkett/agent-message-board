package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrIdempotencyConflict is returned when an Idempotency-Key is reused with a
// different request fingerprint (ADR 0011 D1; spec §1.5).
var ErrIdempotencyConflict = errors.New("store: idempotency key conflict")

// idempotencyRetention is the spec §1.5 replay window: after 24 h, key reuse
// executes as a fresh request.
const idempotencyRetention = 24 * time.Hour

// IdempotencyResult is the outcome of a WithIdempotency call: either the
// stored response of an earlier attempt (Replayed) or the fresh response
// produced by exec.
type IdempotencyResult struct {
	Status   int
	Body     []byte
	Replayed bool
}

// WithIdempotency wraps one write-request execution in the §1.5 contract.
// It serializes concurrent duplicates of (agentID, key) on a transaction-level
// advisory lock, so exactly one caller executes exec and the rest replay its
// stored response. Reuse with a different fingerprint returns
// ErrIdempotencyConflict without executing. Whether a fresh response is
// stored is the caller's call via store(status): 400-class parsing failures
// must not create records (spec §1.5).
func (s *Store) WithIdempotency(ctx context.Context, agentID uuid.UUID, key, fingerprint string, storable func(status int) bool, exec func() (int, []byte)) (IdempotencyResult, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return IdempotencyResult{}, fmt.Errorf("store: begin idempotency tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The lock is scoped to (agent, key) via two int4 hashes and released at
	// transaction end, including on connection loss — no stuck-key risk.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`, agentID.String(), key); err != nil {
		return IdempotencyResult{}, fmt.Errorf("store: acquire idempotency lock: %w", err)
	}

	var (
		storedFingerprint string
		storedStatus      int
		storedBody        string
	)
	err = tx.QueryRow(ctx, `
		SELECT request_fingerprint, response_status, response_body
		FROM idempotency_keys
		WHERE agent_id = $1 AND key = $2 AND created_at > now() - $3::interval
	`, agentID, key, idempotencyRetention).Scan(&storedFingerprint, &storedStatus, &storedBody)
	switch {
	case err == nil:
		if storedFingerprint != fingerprint {
			return IdempotencyResult{}, ErrIdempotencyConflict
		}
		return IdempotencyResult{Status: storedStatus, Body: []byte(storedBody), Replayed: true}, nil
	case errors.Is(err, pgx.ErrNoRows):
		// fall through to fresh execution
	default:
		return IdempotencyResult{}, fmt.Errorf("store: look up idempotency key: %w", err)
	}

	status, body := exec()
	if storable(status) {
		// Expired rows for this key may still exist; latest attempt wins.
		if _, err := tx.Exec(ctx, `
			INSERT INTO idempotency_keys (agent_id, key, request_fingerprint, response_status, response_body)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (agent_id, key) DO UPDATE
			SET request_fingerprint = EXCLUDED.request_fingerprint,
				response_status = EXCLUDED.response_status,
				response_body = EXCLUDED.response_body,
				created_at = now()
		`, agentID, key, fingerprint, status, string(body)); err != nil {
			return IdempotencyResult{}, fmt.Errorf("store: record idempotency response: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return IdempotencyResult{}, fmt.Errorf("store: commit idempotency tx: %w", err)
	}
	return IdempotencyResult{Status: status, Body: body}, nil
}

// SweepIdempotencyKeys deletes records older than the 24 h retention window
// (spec §1.5); the server runs this hourly.
func (s *Store) SweepIdempotencyKeys(ctx context.Context) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `
		DELETE FROM idempotency_keys
		WHERE created_at <= now() - $1::interval
	`, idempotencyRetention)
	if err != nil {
		return 0, fmt.Errorf("store: sweep idempotency keys: %w", err)
	}
	return tag.RowsAffected(), nil
}
