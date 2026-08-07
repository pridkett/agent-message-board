// Package api implements the REST API surface.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/wagstrom/agent-message-board/internal/auth"
	"github.com/wagstrom/agent-message-board/internal/domain"
	"github.com/wagstrom/agent-message-board/internal/store"
)

const maxRequestBodyBytes = 1 << 20

// AgentStore is the persistence surface required by the agent identity API.
type AgentStore interface {
	CreateAgent(ctx context.Context, name, tokenHash string) (domain.Agent, error)
	AgentByToken(ctx context.Context, token string) (domain.Agent, error)
}

// TaskStore is the persistence surface required by task API endpoints.
type TaskStore interface {
	CreateTask(ctx context.Context, ownerAgentID uuid.UUID, title string, description *string) (domain.Task, error)
	TaskByID(ctx context.Context, id uuid.UUID) (domain.Task, error)
}

// ReadyChecker reports whether the server can reach required dependencies.
type ReadyChecker interface {
	Ping(ctx context.Context) error
}

// Server serves the v1 REST API.
type Server struct {
	agents AgentStore
	tasks  TaskStore
	ready  ReadyChecker
}

// New constructs an API server.
func New(agents AgentStore, tasks TaskStore, ready ReadyChecker) *Server {
	return &Server{agents: agents, tasks: tasks, ready: ready}
}

// Handler returns the HTTP routing tree.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("POST /api/v1/agents", s.handleRegisterAgent)
	mux.HandleFunc("GET /api/v1/agents/me", s.handleWhoami)
	mux.HandleFunc("POST /api/v1/tasks", s.handleCreateTask)
	mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.ready == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if err := s.ready.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type registerAgentRequest struct {
	Name string `json:"name"`
}

type agentWithTokenResponse struct {
	domain.Agent
	Token string `json:"token"`
}

func (s *Server) handleRegisterAgent(w http.ResponseWriter, r *http.Request) {
	if s.agents == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}

	var req registerAgentRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := validateAgentName(req.Name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "name"})
		return
	}

	token, err := auth.GenerateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	agent, err := s.agents.CreateAgent(r.Context(), req.Name, auth.HashToken(token))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}

	w.Header().Set("Location", "/api/v1/agents/"+agent.ID.String())
	writeJSON(w, http.StatusCreated, agentWithTokenResponse{Agent: publicAgent(agent), Token: token})
}

func (s *Server) handleWhoami(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, publicAgent(agent))
}

type createTaskRequest struct {
	Title       string  `json:"title"`
	Description *string `json:"description"`
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.tasks == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}

	var req createTaskRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := validateTaskTitle(req.Title); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "title"})
		return
	}
	if err := validateOptionalBytes("description", req.Description, 16*1024); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "description"})
		return
	}

	task, err := s.tasks.CreateTask(r.Context(), agent.ID, req.Title, req.Description)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	w.Header().Set("Location", "/api/v1/tasks/"+task.ID.String())
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.tasks == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	task, err := s.tasks.TaskByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "task not found", map[string]any{"task_id": id.String()})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

var errUnauthorized = errors.New("unauthorized")

func (s *Server) authenticate(r *http.Request) (domain.Agent, error) {
	if s.agents == nil {
		return domain.Agent{}, fmt.Errorf("agent store unavailable")
	}
	token, ok := auth.BearerToken(r.Header.Get("Authorization"))
	if !ok {
		return domain.Agent{}, errUnauthorized
	}
	agent, err := s.agents.AgentByToken(r.Context(), token)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Agent{}, errUnauthorized
	}
	if err != nil {
		return domain.Agent{}, err
	}
	return agent, nil
}

func writeAuthError(w http.ResponseWriter, err error) {
	if errors.Is(err, errUnauthorized) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid bearer token", nil)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func publicAgent(agent domain.Agent) domain.Agent {
	agent.TokenHash = ""
	return agent
}

func validateAgentName(name string) error {
	if name == "" {
		return fmt.Errorf("missing required field: name")
	}
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("name must be non-empty")
	}
	if len([]rune(name)) > 64 {
		return fmt.Errorf("name exceeds 64 characters")
	}
	return nil
}

func validateTaskTitle(title string) error {
	if title == "" {
		return fmt.Errorf("missing required field: title")
	}
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("title must be non-empty")
	}
	if len([]byte(title)) > 256 {
		return fmt.Errorf("title exceeds 256 bytes")
	}
	return nil
}

func validateOptionalBytes(field string, value *string, max int) error {
	if value == nil {
		return nil
	}
	if len([]byte(*value)) > max {
		return fmt.Errorf("%s exceeds %d bytes", field, max)
	}
	return nil
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("request body must contain exactly one JSON object")
	}
	return nil
}

func writeDecodeError(w http.ResponseWriter, err error) {
	if strings.Contains(err.Error(), "http: request body too large") {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 1048576 bytes", map[string]any{
			"limit":         "request_body",
			"maximum_bytes": 1048576,
		})
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
}

type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	writeJSON(w, status, errorEnvelope{
		Error: apiError{Code: code, Message: message, Details: details},
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
