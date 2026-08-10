package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/store"
)

// fakeIdempotencyStore mirrors the store contract in memory: first execution
// is recorded, replays return it verbatim, fingerprint mismatch conflicts.
type fakeIdempotencyStore struct {
	records map[string]store.IdempotencyResult
	prints  map[string]string
	execs   int
}

func newFakeIdempotencyStore() *fakeIdempotencyStore {
	return &fakeIdempotencyStore{records: map[string]store.IdempotencyResult{}, prints: map[string]string{}}
}

func (f *fakeIdempotencyStore) WithIdempotency(_ context.Context, agentID uuid.UUID, key, fingerprint string, storable func(int) bool, exec func() (int, []byte)) (store.IdempotencyResult, error) {
	slot := agentID.String() + "\n" + key
	if stored, ok := f.records[slot]; ok {
		if f.prints[slot] != fingerprint {
			return store.IdempotencyResult{}, store.ErrIdempotencyConflict
		}
		stored.Replayed = true
		return stored, nil
	}
	f.execs++
	status, body := exec()
	result := store.IdempotencyResult{Status: status, Body: body}
	if storable(status) {
		f.records[slot] = result
		f.prints[slot] = fingerprint
	}
	return result, nil
}

func postTask(t *testing.T, handler http.Handler, token, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestIdempotencyReplaySameKey(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	idem := newFakeIdempotencyStore()
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithIdempotencyStore(idem)).Handler()

	body := `{"title":"once"}`
	first := postTask(t, handler, token, "key-1", body)
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d; body=%s", first.Code, first.Body.String())
	}
	if first.Header().Get("Idempotency-Replayed") != "" {
		t.Fatal("fresh response must not carry Idempotency-Replayed")
	}
	second := postTask(t, handler, token, "key-1", body)
	if second.Code != http.StatusCreated {
		t.Fatalf("replay status = %d", second.Code)
	}
	if second.Header().Get("Idempotency-Replayed") != "true" {
		t.Fatal("replay must carry Idempotency-Replayed: true")
	}
	if second.Body.String() != first.Body.String() {
		t.Fatalf("replay body = %s, want %s", second.Body.String(), first.Body.String())
	}
	if idem.execs != 1 {
		t.Fatalf("handler executed %d times, want 1", idem.execs)
	}
}

func TestIdempotencyFingerprintConflict(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithIdempotencyStore(newFakeIdempotencyStore())).Handler()

	if rec := postTask(t, handler, token, "key-1", `{"title":"one"}`); rec.Code != http.StatusCreated {
		t.Fatalf("first status = %d", rec.Code)
	}
	rec := postTask(t, handler, token, "key-1", `{"title":"two"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d; body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "idempotency_key_conflict")
}

func TestIdempotencyKeyTooLong(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithIdempotencyStore(newFakeIdempotencyStore())).Handler()

	rec := postTask(t, handler, token, strings.Repeat("k", 201), `{"title":"x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestIdempotencyParseFailureNotStored(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	idem := newFakeIdempotencyStore()
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithIdempotencyStore(idem)).Handler()

	// A 400 stores no record: the corrected retry with the same key executes.
	if rec := postTask(t, handler, token, "key-1", `{"title":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid status = %d", rec.Code)
	}
	rec := postTask(t, handler, token, "key-1", `{"title":"fixed"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("corrected retry status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if idem.execs != 2 {
		t.Fatalf("handler executed %d times, want 2", idem.execs)
	}
}

func TestIdempotencyWithoutKeyPassesThrough(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	idem := newFakeIdempotencyStore()
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithIdempotencyStore(idem)).Handler()

	if rec := postTask(t, handler, token, "", `{"title":"plain"}`); rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}
	if idem.execs != 0 {
		t.Fatalf("idempotency store consulted %d times for keyless request", idem.execs)
	}
}
