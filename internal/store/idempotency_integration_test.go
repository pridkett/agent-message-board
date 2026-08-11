//go:build integration

package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/store"
)

func storeAll(int) bool { return true }

// fp derives a schema-valid sha256-hex fingerprint from a label (the
// idempotency_keys check constraint requires 64 lowercase hex chars).
func fp(label string) string {
	sum := sha256.Sum256([]byte(label))
	return hex.EncodeToString(sum[:])
}

func TestIdempotencyReplayIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agent, err := s.CreateAgent(ctx, "idem-a", auth.HashToken("coord_idem_a"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	execs := 0
	run := func(fingerprint string) (store.IdempotencyResult, error) {
		return s.WithIdempotency(ctx, agent.ID, "key-1", fingerprint, storeAll, func() (int, []byte) {
			execs++
			return 201, []byte(`{"ok":true}`)
		})
	}

	first, err := run(fp("f-1"))
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if first.Replayed || first.Status != 201 || string(first.Body) != `{"ok":true}` {
		t.Fatalf("first = %+v", first)
	}
	second, err := run(fp("f-1"))
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if !second.Replayed || second.Status != 201 || string(second.Body) != `{"ok":true}` {
		t.Fatalf("second = %+v", second)
	}
	if execs != 1 {
		t.Fatalf("execs = %d, want 1", execs)
	}

	if _, err := run(fp("f-2")); !errors.Is(err, store.ErrIdempotencyConflict) {
		t.Fatalf("fingerprint mismatch error = %v, want ErrIdempotencyConflict", err)
	}
	if execs != 1 {
		t.Fatalf("conflict executed the request: execs = %d", execs)
	}

	// Non-storable statuses leave no record: the next attempt executes fresh.
	no400 := func(status int) bool { return status != 400 }
	if _, err := s.WithIdempotency(ctx, agent.ID, "key-2", fp("f-3"), no400, func() (int, []byte) {
		return 400, []byte(`{"error":"bad"}`)
	}); err != nil {
		t.Fatalf("400 attempt: %v", err)
	}
	retry, err := s.WithIdempotency(ctx, agent.ID, "key-2", fp("f-4"), no400, func() (int, []byte) {
		return 201, []byte(`{"ok":2}`)
	})
	if err != nil {
		t.Fatalf("retry after 400: %v", err)
	}
	if retry.Replayed || retry.Status != 201 {
		t.Fatalf("retry = %+v", retry)
	}
}

func TestIdempotencyConcurrentDuplicatesIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agent, err := s.CreateAgent(ctx, "idem-race", auth.HashToken("coord_idem_race"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	// Spec §1.5: concurrent duplicates yield exactly one effect and both
	// callers receive the same response.
	var execs atomic.Int32
	var wg sync.WaitGroup
	results := make([]store.IdempotencyResult, 8)
	errs := make([]error, 8)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = s.WithIdempotency(ctx, agent.ID, "race-key", fp("f-race"), storeAll, func() (int, []byte) {
				execs.Add(1)
				return 201, []byte(`{"winner":true}`)
			})
		}(i)
	}
	wg.Wait()

	if execs.Load() != 1 {
		t.Fatalf("execs = %d, want exactly 1", execs.Load())
	}
	replays := 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("caller %d error: %v", i, errs[i])
		}
		if results[i].Status != 201 || string(results[i].Body) != `{"winner":true}` {
			t.Fatalf("caller %d result = %+v", i, results[i])
		}
		if results[i].Replayed {
			replays++
		}
	}
	if replays != 7 {
		t.Fatalf("replays = %d, want 7", replays)
	}
}

func TestIdempotencySweepIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agent, err := s.CreateAgent(ctx, "idem-sweep", auth.HashToken("coord_idem_sweep"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	if _, err := s.WithIdempotency(ctx, agent.ID, "old-key", fp("f-old"), storeAll, func() (int, []byte) {
		return 201, []byte(`{}`)
	}); err != nil {
		t.Fatalf("seed record: %v", err)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE idempotency_keys SET created_at = now() - interval '25 hours'`); err != nil {
		t.Fatalf("age record: %v", err)
	}

	// Expired keys no longer replay even before the sweep runs.
	execs := 0
	fresh, err := s.WithIdempotency(ctx, agent.ID, "old-key", fp("f-new"), storeAll, func() (int, []byte) {
		execs++
		return 201, []byte(`{"fresh":true}`)
	})
	if err != nil {
		t.Fatalf("expired reuse: %v", err)
	}
	if fresh.Replayed || execs != 1 {
		t.Fatalf("expired key replayed: %+v execs=%d", fresh, execs)
	}

	if _, err := s.Pool.Exec(ctx, `UPDATE idempotency_keys SET created_at = now() - interval '25 hours'`); err != nil {
		t.Fatalf("age records: %v", err)
	}
	deleted, err := s.SweepIdempotencyKeys(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("swept %d rows, want 1", deleted)
	}
}
