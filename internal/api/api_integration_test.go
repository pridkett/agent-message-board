//go:build integration

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wagstrom/agent-message-board/internal/api"
	"github.com/wagstrom/agent-message-board/internal/store"
)

func TestAgentAPIIntegration(t *testing.T) {
	s := testStore(t)
	handler := api.New(s, s).Handler()

	registerReq := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"api-bot"}`))
	registerRec := httptest.NewRecorder()
	handler.ServeHTTP(registerRec, registerReq)

	if registerRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d; body=%s", registerRec.Code, http.StatusCreated, registerRec.Body.String())
	}

	var registered struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(registerRec.Body.Bytes(), &registered); err != nil {
		t.Fatalf("decode registration response: %v", err)
	}
	if registered.ID == "" || registered.Name != "api-bot" || !strings.HasPrefix(registered.Token, "coord_") {
		t.Fatalf("unexpected registration response: %+v", registered)
	}

	whoamiReq := httptest.NewRequest(http.MethodGet, "/api/v1/agents/me", nil)
	whoamiReq.Header.Set("Authorization", "Bearer "+registered.Token)
	whoamiRec := httptest.NewRecorder()
	handler.ServeHTTP(whoamiRec, whoamiReq)

	if whoamiRec.Code != http.StatusOK {
		t.Fatalf("whoami status = %d, want %d; body=%s", whoamiRec.Code, http.StatusOK, whoamiRec.Body.String())
	}

	var whoami map[string]any
	if err := json.Unmarshal(whoamiRec.Body.Bytes(), &whoami); err != nil {
		t.Fatalf("decode whoami response: %v", err)
	}
	if whoami["id"] != registered.ID {
		t.Fatalf("whoami id = %#v, want %q", whoami["id"], registered.ID)
	}
	if _, ok := whoami["token"]; ok {
		t.Fatalf("whoami leaked token: %#v", whoami)
	}

	var tokenHash string
	err := s.Pool.QueryRow(whoamiReq.Context(), `SELECT token_hash FROM agents WHERE id = $1`, registered.ID).Scan(&tokenHash)
	if err != nil {
		t.Fatalf("read stored token hash: %v", err)
	}
	if tokenHash == registered.Token {
		t.Fatal("database stored plaintext token")
	}
}

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := s.Pool.Exec(ctx, `
		TRUNCATE
			idempotency_keys,
			watches,
			artifacts,
			post_quotes,
			posts,
			task_events,
			tasks,
			agents
		RESTART IDENTITY
	`)
	if err != nil {
		t.Fatalf("clean test database: %v", err)
	}
}
