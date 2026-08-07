package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/wagstrom/agent-message-board/internal/auth"
	"github.com/wagstrom/agent-message-board/internal/domain"
	"github.com/wagstrom/agent-message-board/internal/store"
)

type fakeAgentStore struct {
	createName string
	tokenHash  string
	agent      domain.Agent
	token      string
}

func (f *fakeAgentStore) CreateAgent(_ context.Context, name, tokenHash string) (domain.Agent, error) {
	f.createName = name
	f.tokenHash = tokenHash
	if f.agent.ID == uuid.Nil {
		f.agent = domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      name,
			TokenHash: tokenHash,
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		}
	}
	return f.agent, nil
}

func (f *fakeAgentStore) AgentByToken(_ context.Context, token string) (domain.Agent, error) {
	if token != f.token {
		return domain.Agent{}, store.ErrNotFound
	}
	return f.agent, nil
}

type fakeReady struct {
	err error
}

func (f fakeReady) Ping(context.Context) error {
	return f.err
}

func TestRegisterAgent(t *testing.T) {
	agents := &fakeAgentStore{}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"refactor-bot"}`))
	rec := httptest.NewRecorder()

	New(agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json; charset=utf-8"; got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/agents/0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f" {
		t.Fatalf("Location = %q", got)
	}
	if agents.createName != "refactor-bot" {
		t.Fatalf("stored name = %q", agents.createName)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	token, ok := body["token"].(string)
	if !ok || !strings.HasPrefix(token, auth.TokenPrefix) {
		t.Fatalf("token = %#v, want coord_ token", body["token"])
	}
	if body["token_hash"] != nil {
		t.Fatalf("response leaked token_hash: %#v", body)
	}
	if agents.tokenHash != auth.HashToken(token) {
		t.Fatalf("stored hash does not match returned token")
	}
}

func TestRegisterAgentRejectsUnknownField(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"bot","extra":true}`))
	rec := httptest.NewRecorder()

	New(&fakeAgentStore{}, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestWhoami(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["name"] != "refactor-bot" {
		t.Fatalf("name = %#v", body["name"])
	}
	if body["token"] != nil || body["token_hash"] != nil {
		t.Fatalf("whoami leaked credential material: %#v", body)
	}
}

func TestWhoamiRejectsMissingToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/me", nil)
	rec := httptest.NewRecorder()

	New(&fakeAgentStore{}, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	assertErrorCode(t, rec.Body.Bytes(), "unauthorized")
}

func TestReadyzUnavailable(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()

	New(nil, fakeReady{err: errors.New("down")}).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	assertErrorCode(t, rec.Body.Bytes(), "unavailable")
}

func assertErrorCode(t *testing.T, body []byte, want string) {
	t.Helper()
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if envelope.Error.Code != want {
		t.Fatalf("error code = %q, want %q; body=%s", envelope.Error.Code, want, string(body))
	}
}
