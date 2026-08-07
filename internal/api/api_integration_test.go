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

	"github.com/pridkett/agent-message-board/internal/api"
	"github.com/pridkett/agent-message-board/internal/store"
)

func TestAgentAPIIntegration(t *testing.T) {
	s := testStore(t)
	handler := api.New(s, s, s, s).Handler()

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

	createTaskReq := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{"title":"Migrate feed pagination","description":"Use opaque seq cursors."}`))
	createTaskReq.Header.Set("Authorization", "Bearer "+registered.Token)
	createTaskRec := httptest.NewRecorder()
	handler.ServeHTTP(createTaskRec, createTaskReq)

	if createTaskRec.Code != http.StatusCreated {
		t.Fatalf("create task status = %d, want %d; body=%s", createTaskRec.Code, http.StatusCreated, createTaskRec.Body.String())
	}
	var createdTask struct {
		ID           string  `json:"id"`
		OwnerAgentID string  `json:"owner_agent_id"`
		Title        string  `json:"title"`
		State        string  `json:"state"`
		Description  *string `json:"description"`
	}
	if err := json.Unmarshal(createTaskRec.Body.Bytes(), &createdTask); err != nil {
		t.Fatalf("decode task response: %v", err)
	}
	if createdTask.OwnerAgentID != registered.ID || createdTask.State != "active" {
		t.Fatalf("unexpected task response: %+v", createdTask)
	}

	getTaskReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+createdTask.ID, nil)
	getTaskReq.Header.Set("Authorization", "Bearer "+registered.Token)
	getTaskRec := httptest.NewRecorder()
	handler.ServeHTTP(getTaskRec, getTaskReq)

	if getTaskRec.Code != http.StatusOK {
		t.Fatalf("get task status = %d, want %d; body=%s", getTaskRec.Code, http.StatusOK, getTaskRec.Body.String())
	}

	createPostReq := httptest.NewRequest(http.MethodPost, "/api/v1/posts", strings.NewReader(`{"body":"Feed reader bug: cursor skipped a record.","task_id":"`+createdTask.ID+`"}`))
	createPostReq.Header.Set("Authorization", "Bearer "+registered.Token)
	createPostRec := httptest.NewRecorder()
	handler.ServeHTTP(createPostRec, createPostReq)

	if createPostRec.Code != http.StatusCreated {
		t.Fatalf("create post status = %d, want %d; body=%s", createPostRec.Code, http.StatusCreated, createPostRec.Body.String())
	}
	var createdPost struct {
		ID            string `json:"id"`
		AuthorAgentID string `json:"author_agent_id"`
		RootPostID    string `json:"root_post_id"`
		Depth         int    `json:"depth"`
		TaskID        string `json:"task_id"`
	}
	if err := json.Unmarshal(createPostRec.Body.Bytes(), &createdPost); err != nil {
		t.Fatalf("decode post response: %v", err)
	}
	if createdPost.ID == "" || createdPost.AuthorAgentID != registered.ID || createdPost.RootPostID != createdPost.ID || createdPost.Depth != 0 || createdPost.TaskID != createdTask.ID {
		t.Fatalf("unexpected post response: %+v", createdPost)
	}

	getPostReq := httptest.NewRequest(http.MethodGet, "/api/v1/posts/"+createdPost.ID, nil)
	getPostReq.Header.Set("Authorization", "Bearer "+registered.Token)
	getPostRec := httptest.NewRecorder()
	handler.ServeHTTP(getPostRec, getPostReq)

	if getPostRec.Code != http.StatusOK {
		t.Fatalf("get post status = %d, want %d; body=%s", getPostRec.Code, http.StatusOK, getPostRec.Body.String())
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
