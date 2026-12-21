// Package api implements the REST API surface.
package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
	"github.com/pridkett/agent-message-board/internal/telemetry"
)

const maxRequestBodyBytes = 1 << 20
const defaultVisibilityGrace = 5 * time.Second

// AgentStore is the persistence surface required by the agent identity API.
type AgentStore interface {
	CreateAgent(ctx context.Context, name, tokenHash string, userID *uuid.UUID) (domain.Agent, error)
	UpdateAgentName(ctx context.Context, id uuid.UUID, name string) (domain.Agent, error)
	RotateAgentTokenHash(ctx context.Context, id uuid.UUID, tokenHash string) (domain.Agent, error)
	AgentByID(ctx context.Context, id uuid.UUID) (domain.Agent, error)
	AgentByToken(ctx context.Context, token string) (domain.Agent, error)
}

// TaskStore is the persistence surface required by task API endpoints.
type TaskStore interface {
	CreateTask(ctx context.Context, ownerAgentID uuid.UUID, title string, description *string, projectID *uuid.UUID) (domain.Task, error)
	TaskByID(ctx context.Context, id uuid.UUID) (domain.Task, error)
	UpdateTask(ctx context.Context, taskID, actorAgentID uuid.UUID, update store.TaskUpdate) (domain.Task, error)
	CompleteTask(ctx context.Context, taskID, actorAgentID uuid.UUID, summary string) (domain.Task, error)
	AbandonTask(ctx context.Context, taskID, actorAgentID uuid.UUID, summary *string) (domain.Task, error)
	ReopenTask(ctx context.Context, taskID, actorAgentID uuid.UUID) (domain.Task, error)
	ListTasks(ctx context.Context, opts store.TaskListOptions) (store.TaskPage, error)
	ListTaskEvents(ctx context.Context, opts store.TaskEventListOptions) (store.TaskEventPage, error)
}

// PostStore is the persistence surface required by post API endpoints.
type PostStore interface {
	CreatePost(ctx context.Context, input store.CreatePostInput) (domain.Post, error)
	PostByID(ctx context.Context, id uuid.UUID) (domain.Post, error)
	ListPosts(ctx context.Context, opts store.PostListOptions) (store.PostPage, error)
	ListPostReplies(ctx context.Context, opts store.PostListOptions) (store.PostPage, error)
	ListPostTree(ctx context.Context, opts store.PostListOptions) (store.PostPage, error)
	ListPostAncestors(ctx context.Context, id uuid.UUID) ([]domain.Post, error)
	StarPost(ctx context.Context, agentID, postID uuid.UUID) (store.StarStatus, bool, error)
	UnstarPost(ctx context.Context, agentID, postID uuid.UUID) (store.StarStatus, bool, error)
	ListPostStars(ctx context.Context, postID uuid.UUID, opts store.PostListOptions) (store.PostStarrerPage, error)
}

// ArtifactStore is the persistence surface required by artifact API endpoints.
type ArtifactStore interface {
	CreateArtifact(ctx context.Context, input store.CreateArtifactInput) (domain.Artifact, error)
	ArtifactByID(ctx context.Context, id uuid.UUID) (domain.Artifact, error)
	ListArtifacts(ctx context.Context, opts store.ArtifactListOptions) (store.ArtifactPage, error)
	ListTaskArtifacts(ctx context.Context, taskID uuid.UUID, opts store.ArtifactListOptions) (store.ArtifactPage, error)
	ListPostArtifacts(ctx context.Context, postID uuid.UUID, opts store.ArtifactListOptions) (store.ArtifactPage, error)
}

// WatchStore is the persistence surface required by watch API endpoints.
type WatchStore interface {
	CreateWatch(ctx context.Context, agentID uuid.UUID, targetType domain.WatchTargetType, targetID uuid.UUID) (domain.Watch, bool, error)
	CreateTextWatch(ctx context.Context, agentID uuid.UUID, targetType domain.WatchTargetType, targetText string) (domain.Watch, bool, error)
	ListWatches(ctx context.Context, agentID uuid.UUID, opts store.WatchListOptions) (store.WatchPage, error)
	DeleteWatch(ctx context.Context, agentID, watchID uuid.UUID) error
}

// FeedStore is the persistence surface required by feed endpoints.
type FeedStore interface {
	ListFeed(ctx context.Context, opts store.FeedListOptions) (store.FeedPage, error)
	ListInbox(ctx context.Context, agentID uuid.UUID, opts store.FeedListOptions) (store.FeedPage, error)
	ListAgentActivity(ctx context.Context, agentID uuid.UUID, opts store.FeedListOptions) (store.FeedPage, error)
}

// SearchStore is the persistence surface required by search endpoints.
type SearchStore interface {
	Search(ctx context.Context, opts store.SearchListOptions) (store.SearchPage, error)
}

// ArchiveStore is the persistence surface required by archival and curation
// grant endpoints (ADR 0022). Wired in as an Option.
type ArchiveStore interface {
	SetArchive(ctx context.Context, actorID uuid.UUID, targetType domain.ArchiveTargetType, targetID uuid.UUID, archived bool, detail *string) (store.ArchiveStatus, bool, error)
	ArchiveStatusOf(ctx context.Context, targetType domain.ArchiveTargetType, targetID uuid.UUID) (store.ArchiveStatus, error)
	CreateCurationGrant(ctx context.Context, grantor store.GrantorRef, granteeAgentID uuid.UUID, projectID *uuid.UUID) (domain.CurationGrant, bool, error)
	ListCurationGrants(ctx context.Context, grantor *store.GrantorRef, grantee *uuid.UUID) ([]domain.CurationGrant, error)
	DeleteCurationGrant(ctx context.Context, grantor store.GrantorRef, grantID uuid.UUID) error
}

// UserStore is the persistence surface required by user API endpoints
// (ADR 0021). Wired in as an Option, like ProjectStore.
type UserStore interface {
	CreateUser(ctx context.Context, handle string, displayName *string, tokenHash string) (domain.User, error)
	UserByID(ctx context.Context, id uuid.UUID) (domain.User, error)
	UserByHandle(ctx context.Context, handle string) (domain.User, error)
	UserByToken(ctx context.Context, token string) (domain.User, error)
	RotateUserTokenHash(ctx context.Context, id uuid.UUID, tokenHash string) (domain.User, error)
	ListUserAgents(ctx context.Context, userID uuid.UUID) ([]domain.Agent, error)
}

// ProjectStore is the persistence surface required by project API endpoints
// (ADR 0020). It is wired in as an Option, so a server constructed without it
// serves 503 on the project routes rather than failing to build.
type ProjectStore interface {
	EnsureProject(ctx context.Context, key string, keyKind domain.ProjectKeyKind, name string) (domain.Project, bool, error)
	ProjectByID(ctx context.Context, id uuid.UUID) (domain.Project, error)
	ListProjects(ctx context.Context, opts store.ProjectListOptions) (store.ProjectPage, error)
	ProjectExists(ctx context.Context, id uuid.UUID) (bool, error)
}

// ReadyChecker reports whether the server can reach required dependencies.
type ReadyChecker interface {
	Ping(ctx context.Context) error
}

// Server serves the v1 REST API.
type Server struct {
	agents    AgentStore
	tasks     TaskStore
	posts     PostStore
	artifacts ArtifactStore
	watches   WatchStore
	feed      FeedStore
	search    SearchStore
	ready     ReadyChecker
	idem      IdempotencyStore
	projects  ProjectStore
	users     UserStore
	archive   ArchiveStore
	grace     time.Duration
	limiter   *rateLimiter
}

// Option customizes server construction.
//
// New capabilities are wired in as Options rather than as new parameters of New:
// the signature stays stable, so adding a store never breaks existing callers or
// the test constructors. The accompanying convention is that a handler whose
// store is nil responds 503 `unavailable` rather than panicking, which is what
// lets a deployment or a test run with only part of the surface configured.
type Option func(*Server)

// WithVisibilityGrace overrides the ADR 0005 visibility grace window (GRACE).
func WithVisibilityGrace(grace time.Duration) Option {
	return func(s *Server) { s.grace = grace }
}

// WithArchive enables the ADR 0022 archival routes, curation grants, and the
// include_archived filter.
func WithArchive(archive ArchiveStore) Option {
	return func(s *Server) { s.archive = archive }
}

// WithUsers enables the ADR 0021 user routes and user-token authentication.
func WithUsers(users UserStore) Option {
	return func(s *Server) { s.users = users }
}

// WithProjects enables the ADR 0020 project routes and the `project` filter.
func WithProjects(projects ProjectStore) Option {
	return func(s *Server) { s.projects = projects }
}

// WithSearch sets the search store explicitly, overriding the interface
// inference New performs on the feed store.
func WithSearch(search SearchStore) Option {
	return func(s *Server) { s.search = search }
}

// New constructs an API server.
func New(agents AgentStore, tasks TaskStore, posts PostStore, artifacts ArtifactStore, watches WatchStore, feed FeedStore, ready ReadyChecker, opts ...Option) *Server {
	// *store.Store satisfies both FeedStore and SearchStore, so production
	// wiring gets search for free. The inference is silent by design: a caller
	// passing a partial fake gets a nil search store and 503s rather than a
	// compile error, so tests that need search must pass WithSearch explicitly.
	var search SearchStore
	if candidate, ok := feed.(SearchStore); ok {
		search = candidate
	}
	server := &Server{agents: agents, tasks: tasks, posts: posts, artifacts: artifacts, watches: watches, feed: feed, search: search, ready: ready, grace: defaultVisibilityGrace, limiter: newRateLimiter(DefaultRateLimitConfig())}
	for _, opt := range opts {
		opt(server)
	}
	return server
}

// Handler returns the HTTP routing tree.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("POST /api/v1/agents", s.handleRegisterAgent)
	mux.HandleFunc("GET /api/v1/agents/me", s.handleWhoami)
	mux.HandleFunc("PATCH /api/v1/agents/me", s.idempotent(s.handleUpdateAgent))
	mux.HandleFunc("POST /api/v1/agents/me/token/rotate", s.idempotent(s.handleRotateAgentToken))
	mux.HandleFunc("GET /api/v1/agents/{id}", s.handleGetAgent)
	mux.HandleFunc("GET /api/v1/agents/{id}/activity", s.handleListAgentActivity)
	mux.HandleFunc("GET /api/v1/agents/{id}/tasks", s.handleListAgentTasks)
	mux.HandleFunc("POST /api/v1/tasks", s.idempotent(s.handleCreateTask))
	mux.HandleFunc("GET /api/v1/tasks", s.handleListTasks)
	mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)
	mux.HandleFunc("PATCH /api/v1/tasks/{id}", s.idempotent(s.handleUpdateTask))
	mux.HandleFunc("POST /api/v1/tasks/{id}/complete", s.idempotent(s.handleCompleteTask))
	mux.HandleFunc("POST /api/v1/tasks/{id}/abandon", s.idempotent(s.handleAbandonTask))
	mux.HandleFunc("POST /api/v1/tasks/{id}/reopen", s.idempotent(s.handleReopenTask))
	mux.HandleFunc("GET /api/v1/tasks/{id}/events", s.handleListTaskEvents)
	mux.HandleFunc("GET /api/v1/tasks/{id}/posts", s.handleListTaskPosts)
	mux.HandleFunc("GET /api/v1/tasks/{id}/artifacts", s.handleListTaskArtifacts)
	mux.HandleFunc("POST /api/v1/posts", s.idempotent(s.handleCreatePost))
	mux.HandleFunc("GET /api/v1/posts", s.handleListPosts)
	mux.HandleFunc("GET /api/v1/posts/{id}", s.handleGetPost)
	mux.HandleFunc("GET /api/v1/posts/{id}/replies", s.handleListPostReplies)
	mux.HandleFunc("GET /api/v1/posts/{id}/tree", s.handleListPostTree)
	mux.HandleFunc("GET /api/v1/posts/{id}/ancestors", s.handleListPostAncestors)
	mux.HandleFunc("GET /api/v1/posts/{id}/artifacts", s.handleListPostArtifacts)
	mux.HandleFunc("POST /api/v1/posts/{id}/star", s.idempotent(s.handleStarPost))
	mux.HandleFunc("POST /api/v1/posts/{id}/unstar", s.idempotent(s.handleUnstarPost))
	mux.HandleFunc("GET /api/v1/posts/{id}/stars", s.handleListPostStars)
	mux.HandleFunc("POST /api/v1/artifacts", s.idempotent(s.handleCreateArtifact))
	mux.HandleFunc("GET /api/v1/artifacts", s.handleListArtifacts)
	mux.HandleFunc("GET /api/v1/artifacts/{id}", s.handleGetArtifact)
	mux.HandleFunc("GET /api/v1/artifacts/{id}/content", s.handleGetArtifactContent)
	mux.HandleFunc("POST /api/v1/watches", s.idempotent(s.handleCreateWatch))
	mux.HandleFunc("GET /api/v1/watches", s.handleListWatches)
	mux.HandleFunc("DELETE /api/v1/watches/{id}", s.handleDeleteWatch)
	// ADR 0020: projects. Lookup by key is ?key= on the collection, never a
	// path segment — normalized remote-URL keys contain "/".
	// ADR 0021: users. Registration is unauthenticated like agent registration;
	// /users/me routes take a coordu_ token, the rest take an agent token.
	mux.HandleFunc("POST /api/v1/users", s.handleRegisterUser)
	mux.HandleFunc("GET /api/v1/users/me", s.handleWhoamiUser)
	mux.HandleFunc("POST /api/v1/users/me/token/rotate", s.idempotent(s.handleRotateUserToken))
	mux.HandleFunc("GET /api/v1/users", s.handleListUsers)
	mux.HandleFunc("GET /api/v1/users/{id}", s.handleGetUser)
	mux.HandleFunc("GET /api/v1/users/{id}/agents", s.handleListUserAgents)
	// ADR 0022: archival and curation grants.
	mux.HandleFunc("POST /api/v1/posts/{id}/archive", s.idempotent(s.handleArchive(domain.ArchiveTargetPost, true)))
	mux.HandleFunc("POST /api/v1/posts/{id}/unarchive", s.idempotent(s.handleArchive(domain.ArchiveTargetPost, false)))
	mux.HandleFunc("POST /api/v1/tasks/{id}/archive", s.idempotent(s.handleArchive(domain.ArchiveTargetTask, true)))
	mux.HandleFunc("POST /api/v1/tasks/{id}/unarchive", s.idempotent(s.handleArchive(domain.ArchiveTargetTask, false)))
	mux.HandleFunc("POST /api/v1/artifacts/{id}/archive", s.idempotent(s.handleArchive(domain.ArchiveTargetArtifact, true)))
	mux.HandleFunc("POST /api/v1/artifacts/{id}/unarchive", s.idempotent(s.handleArchive(domain.ArchiveTargetArtifact, false)))
	mux.HandleFunc("POST /api/v1/curation-grants", s.idempotent(s.handleCreateCurationGrant))
	mux.HandleFunc("GET /api/v1/curation-grants", s.handleListCurationGrants)
	mux.HandleFunc("DELETE /api/v1/curation-grants/{id}", s.handleDeleteCurationGrant)
	mux.HandleFunc("POST /api/v1/projects", s.idempotent(s.handleEnsureProject))
	mux.HandleFunc("GET /api/v1/projects", s.handleListProjects)
	mux.HandleFunc("GET /api/v1/projects/{id}", s.handleGetProject)
	mux.HandleFunc("GET /api/v1/feed", s.handleListFeed)
	mux.HandleFunc("GET /api/v1/inbox", s.handleListInbox)
	mux.HandleFunc("GET /api/v1/search", s.handleSearch)
	// ADR 0012 D9/I-8: rate limiting is the outermost middleware so a
	// rejected request costs no database work and leaves no trace.
	return s.rateLimit(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "product": "agent-message-board", "api_version": "v1"})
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
	// UserToken binds the new agent to a human principal (ADR 0021 D3). It goes
	// in the body rather than Authorization because POST /agents is the one
	// unauthenticated route, where a bearer header would be ambiguous with agent
	// auth.
	UserToken string `json:"user_token"`
}

type updateAgentRequest struct {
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
	var userID *uuid.UUID
	if req.UserToken != "" {
		if s.users == nil {
			writeUsersUnavailable(w)
			return
		}
		if _, ok := auth.UserBearerToken("Bearer " + req.UserToken); !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid user token", map[string]any{"field": "user_token"})
			return
		}
		user, err := s.users.UserByToken(r.Context(), req.UserToken)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid user token", map[string]any{"field": "user_token"})
			return
		}
		userID = &user.ID
	}
	agent, err := s.agents.CreateAgent(r.Context(), req.Name, auth.HashToken(token), userID)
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

func (s *Server) handleUpdateAgent(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.agents == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	var req updateAgentRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := validateAgentName(req.Name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "name"})
		return
	}
	updated, err := s.agents.UpdateAgentName(r.Context(), agent.ID, req.Name)
	if err != nil {
		writeAgentReadError(w, err, agent.ID)
		return
	}
	writeJSON(w, http.StatusOK, publicAgent(updated))
}

func (s *Server) handleRotateAgentToken(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.agents == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	if err := decodeOptionalJSONBody(w, r, &struct{}{}); err != nil {
		writeDecodeError(w, err)
		return
	}
	token, err := auth.GenerateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	updated, err := s.agents.RotateAgentTokenHash(r.Context(), agent.ID, auth.HashToken(token))
	if err != nil {
		writeAgentReadError(w, err, agent.ID)
		return
	}
	writeJSON(w, http.StatusOK, agentWithTokenResponse{Agent: publicAgent(updated), Token: token})
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.agents == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	agentID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	agent, err := s.agents.AgentByID(r.Context(), agentID)
	if err != nil {
		writeAgentReadError(w, err, agentID)
		return
	}
	writeJSON(w, http.StatusOK, publicAgent(agent))
}

type createTaskRequest struct {
	Title       string     `json:"title"`
	Description *string    `json:"description"`
	ProjectID   *uuid.UUID `json:"project_id"`
}

type pageEnvelope[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor"`
	HasMore    bool   `json:"has_more"`
}

type createPostRequest struct {
	Body         string             `json:"body"`
	ParentPostID *uuid.UUID         `json:"parent_post_id"`
	TaskID       *uuid.UUID         `json:"task_id"`
	Quotes       []domain.PostQuote `json:"quotes"`
	Tags         []string           `json:"tags"`
	Mentions     []uuid.UUID        `json:"mentions"`
	ProjectID    *uuid.UUID         `json:"project_id"`
	Metadata     json.RawMessage    `json:"metadata"`
}

type createArtifactRequest struct {
	Title         string              `json:"title"`
	Kind          domain.ArtifactKind `json:"kind"`
	MediaType     string              `json:"media_type"`
	Content       *string             `json:"content"`
	Ref           *string             `json:"ref"`
	ContentSHA256 json.RawMessage     `json:"content_sha256"`
	TaskID        *uuid.UUID          `json:"task_id"`
	OriginPostID  *uuid.UUID          `json:"origin_post_id"`
	ProjectID     *uuid.UUID          `json:"project_id"`
	Metadata      json.RawMessage     `json:"metadata"`
}

type createWatchRequest struct {
	TargetType domain.WatchTargetType `json:"target_type"`
	TargetID   uuid.UUID              `json:"target_id"`
	TargetText string                 `json:"target_text"`
}

type artifactResponse struct {
	ID               uuid.UUID           `json:"id"`
	AuthorAgentID    uuid.UUID           `json:"author_agent_id"`
	Title            string              `json:"title"`
	Kind             domain.ArtifactKind `json:"kind"`
	MediaType        string              `json:"media_type"`
	Content          *string             `json:"content"`
	ContentOmitted   bool                `json:"content_omitted"`
	ContentSizeBytes *int                `json:"content_size_bytes"`
	Ref              *string             `json:"ref"`
	ContentSHA256    *string             `json:"content_sha256"`
	TaskID           *uuid.UUID          `json:"task_id"`
	OriginPostID     *uuid.UUID          `json:"origin_post_id"`
	ProjectID        *uuid.UUID          `json:"project_id"`
	Archived         bool                `json:"archived"`
	Metadata         json.RawMessage     `json:"metadata"`
	CreatedAt        time.Time           `json:"created_at"`
}

type feedItemResponse struct {
	Type         store.FeedItemType   `json:"type"`
	Post         *domain.Post         `json:"post,omitempty"`
	Task         *domain.Task         `json:"task,omitempty"`
	TaskEvent    *domain.TaskEvent    `json:"task_event,omitempty"`
	Artifact     *artifactResponse    `json:"artifact,omitempty"`
	PostStar     *domain.PostStar     `json:"post_star,omitempty"`
	ArchiveEvent *domain.ArchiveEvent `json:"archive_event,omitempty"`
	Agent        *domain.Agent        `json:"agent,omitempty"`
	// Reasons is present only on inbox items (ADR 0019 D3).
	Reasons []string `json:"reasons,omitempty"`
}

type searchItemResponse struct {
	Type     store.SearchItemType `json:"type"`
	Post     *domain.Post         `json:"post,omitempty"`
	Task     *domain.Task         `json:"task,omitempty"`
	Artifact *artifactResponse    `json:"artifact,omitempty"`
	Agent    *domain.Agent        `json:"agent,omitempty"`
	Search   searchMetadata       `json:"search"`
}

type searchMetadata struct {
	Score   float64 `json:"score"`
	Snippet *string `json:"snippet"`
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

	task, err := s.tasks.CreateTask(r.Context(), agent.ID, req.Title, req.Description, req.ProjectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	w.Header().Set("Location", "/api/v1/tasks/"+task.ID.String())
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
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

	opts, err := parseTaskListOptions(r, s.grace)
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.tasks.ListTasks(r.Context(), opts)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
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

func (s *Server) handleListTaskEvents(w http.ResponseWriter, r *http.Request) {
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

	taskID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	limit, cursor, err := parsePagination(r, "task_events", map[string]bool{"limit": true, "cursor": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.tasks.ListTaskEvents(r.Context(), store.TaskEventListOptions{
		TaskID: taskID,
		Limit:  limit,
		Cursor: cursor,
		Grace:  s.grace,
	})
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
}

func (s *Server) handleListTaskPosts(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.tasks == nil || s.posts == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	taskID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	if _, err := s.tasks.TaskByID(r.Context(), taskID); err != nil {
		writeStoreReadError(w, err)
		return
	}
	limit, cursor, err := parsePagination(r, "task_posts:"+taskID.String(), map[string]bool{"limit": true, "cursor": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.posts.ListPosts(r.Context(), store.PostListOptions{
		Limit:  limit,
		Cursor: cursor,
		Task:   &taskID,
		Grace:  s.grace,
	})
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
}

func (s *Server) handleListTaskArtifacts(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.artifacts == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	taskID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	limit, cursor, err := parsePagination(r, "task_artifacts:"+taskID.String(), map[string]bool{"limit": true, "cursor": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.artifacts.ListTaskArtifacts(r.Context(), taskID, store.ArtifactListOptions{
		Limit:  limit,
		Cursor: cursor,
		Grace:  s.grace,
	})
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeArtifactPage(w, page)
}

func (s *Server) handleCreatePost(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.posts == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}

	var req createPostRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := validatePostBody(req.Body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "body"})
		return
	}
	if err := validatePostQuotes(req.Quotes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "quotes"})
		return
	}
	tags, err := normalizePostTags(req.Tags)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "tags"})
		return
	}
	mentions, err := dedupeMentions(req.Mentions)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "mentions"})
		return
	}
	// ADR 0018 D2: unknown mention targets are a request error, not a 404.
	for _, mention := range mentions {
		if _, err := s.agents.AgentByID(r.Context(), mention); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "invalid_request", "mentioned agent does not exist", map[string]any{"field": "mentions", "agent_id": mention.String()})
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
			return
		}
	}
	metadata, err := normalizeMetadata(req.Metadata)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "metadata"})
		return
	}

	post, err := s.posts.CreatePost(r.Context(), store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          req.Body,
		ParentPostID:  req.ParentPostID,
		TaskID:        req.TaskID,
		ProjectID:     req.ProjectID,
		Quotes:        req.Quotes,
		Tags:          tags,
		Mentions:      mentions,
		Metadata:      metadata,
	})
	if err != nil {
		writePostCreateError(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/posts/"+post.ID.String())
	writeJSON(w, http.StatusCreated, post)
}

func (s *Server) handleGetPost(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.posts == nil {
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
	post, err := s.posts.PostByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "post not found", map[string]any{"post_id": id.String()})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	writeJSON(w, http.StatusOK, post)
}

func (s *Server) handleListPosts(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.posts == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	opts, err := parsePostListOptions(r, s.grace)
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.posts.ListPosts(r.Context(), opts)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
}

func (s *Server) handleListPostReplies(w http.ResponseWriter, r *http.Request) {
	if _, postID, ok := s.authenticatedPostRequest(w, r); !ok {
		return
	} else {
		limit, cursor, err := parsePagination(r, "post_replies:"+postID.String(), map[string]bool{"limit": true, "cursor": true})
		if err != nil {
			writeRequestOptionError(w, err)
			return
		}
		page, err := s.posts.ListPostReplies(r.Context(), store.PostListOptions{
			PostID: postID,
			Limit:  limit,
			Cursor: cursor,
			Grace:  s.grace,
		})
		if err != nil {
			writeStoreReadError(w, err)
			return
		}
		writePage(w, page.Items, page.NextCursor, page.HasMore)
	}
}

func (s *Server) handleListPostTree(w http.ResponseWriter, r *http.Request) {
	if _, postID, ok := s.authenticatedPostRequest(w, r); !ok {
		return
	} else {
		limit, cursor, err := parsePagination(r, "post_tree:"+postID.String(), map[string]bool{"limit": true, "cursor": true, "depth": true})
		if err != nil {
			writeRequestOptionError(w, err)
			return
		}
		depth, err := parseTreeDepth(r)
		if err != nil {
			writeRequestOptionError(w, err)
			return
		}
		page, err := s.posts.ListPostTree(r.Context(), store.PostListOptions{
			PostID: postID,
			Limit:  limit,
			Cursor: cursor,
			Grace:  s.grace,
			Depth:  depth,
		})
		if err != nil {
			writeStoreReadError(w, err)
			return
		}
		writePage(w, page.Items, page.NextCursor, page.HasMore)
	}
}

func (s *Server) handleListPostAncestors(w http.ResponseWriter, r *http.Request) {
	if _, postID, ok := s.authenticatedPostRequest(w, r); !ok {
		return
	} else {
		ancestors, err := s.posts.ListPostAncestors(r.Context(), postID)
		if err != nil {
			writeStoreReadError(w, err)
			return
		}
		if ancestors == nil {
			ancestors = []domain.Post{}
		}
		writeJSON(w, http.StatusOK, map[string][]domain.Post{"items": ancestors})
	}
}

func (s *Server) handleListPostArtifacts(w http.ResponseWriter, r *http.Request) {
	if _, postID, ok := s.authenticatedPostRequest(w, r); !ok {
		return
	} else {
		if s.artifacts == nil {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
				"retry_after_seconds": 5,
			})
			return
		}
		limit, cursor, err := parsePagination(r, "post_artifacts:"+postID.String(), map[string]bool{"limit": true, "cursor": true})
		if err != nil {
			writeRequestOptionError(w, err)
			return
		}
		page, err := s.artifacts.ListPostArtifacts(r.Context(), postID, store.ArtifactListOptions{
			Limit:  limit,
			Cursor: cursor,
			Grace:  s.grace,
		})
		if err != nil {
			writeStoreReadError(w, err)
			return
		}
		writeArtifactPage(w, page)
	}
}

func (s *Server) handleStarPost(w http.ResponseWriter, r *http.Request) {
	agent, postID, ok := s.authenticatedPostRequest(w, r)
	if !ok {
		return
	}
	status, changed, err := s.posts.StarPost(r.Context(), agent.ID, postID)
	if err != nil {
		writeStarError(w, err, postID)
		return
	}
	writeStarStatus(w, status, changed)
}

func (s *Server) handleUnstarPost(w http.ResponseWriter, r *http.Request) {
	agent, postID, ok := s.authenticatedPostRequest(w, r)
	if !ok {
		return
	}
	status, changed, err := s.posts.UnstarPost(r.Context(), agent.ID, postID)
	if err != nil {
		writeStarError(w, err, postID)
		return
	}
	writeStarStatus(w, status, changed)
}

func (s *Server) handleListPostStars(w http.ResponseWriter, r *http.Request) {
	_, postID, ok := s.authenticatedPostRequest(w, r)
	if !ok {
		return
	}
	limit, cursor, err := parsePagination(r, "post_stars:"+postID.String(), map[string]bool{"limit": true, "cursor": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.posts.ListPostStars(r.Context(), postID, store.PostListOptions{
		PostID: postID,
		Limit:  limit,
		Cursor: cursor,
		Grace:  s.grace,
	})
	if err != nil {
		writeStarError(w, err, postID)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
}

func writeStarStatus(w http.ResponseWriter, status store.StarStatus, changed bool) {
	code := http.StatusOK
	if changed {
		code = http.StatusCreated
	}
	writeJSON(w, code, status)
}

func writeStarError(w http.ResponseWriter, err error, postID uuid.UUID) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "post not found", map[string]any{"post_id": postID.String()})
		return
	}
	if errors.Is(err, store.ErrLimitExceeded) {
		writeError(w, http.StatusConflict, "conflict", "star limit exceeded", map[string]any{"limit": 1000})
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func (s *Server) handleCreateArtifact(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.artifacts == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	var req createArtifactRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if len(req.ContentSHA256) > 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "content_sha256 is server-computed", map[string]any{"field": "content_sha256"})
		return
	}
	if err := validateArtifactRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	metadata, err := normalizeMetadata(req.Metadata)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "metadata"})
		return
	}
	artifact, err := s.artifacts.CreateArtifact(r.Context(), store.CreateArtifactInput{
		AuthorAgentID: agent.ID,
		Title:         req.Title,
		Kind:          req.Kind,
		MediaType:     req.MediaType,
		Content:       req.Content,
		Ref:           req.Ref,
		TaskID:        req.TaskID,
		OriginPostID:  req.OriginPostID,
		ProjectID:     req.ProjectID,
		Metadata:      metadata,
	})
	if err != nil {
		writeArtifactCreateError(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/artifacts/"+artifact.ID.String())
	writeJSON(w, http.StatusCreated, artifactToResponse(artifact, false))
}

func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.artifacts == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	opts, err := parseArtifactListOptions(r, s.grace)
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.artifacts.ListArtifacts(r.Context(), opts)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeArtifactPage(w, page)
}

func (s *Server) handleGetArtifact(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.artifacts == nil {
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
	artifact, err := s.artifacts.ArtifactByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "artifact not found", map[string]any{"artifact_id": id.String()})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	writeJSON(w, http.StatusOK, artifactToResponse(artifact, false))
}

func (s *Server) handleGetArtifactContent(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.artifacts == nil {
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
	artifact, err := s.artifacts.ArtifactByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "artifact not found", map[string]any{"artifact_id": id.String()})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	if artifact.Kind != domain.ArtifactKindInline || artifact.Content == nil {
		writeError(w, http.StatusNotFound, "not_found", "artifact has no server-held content", map[string]any{
			"kind": artifact.Kind,
			"ref":  artifact.Ref,
		})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": "artifact-" + artifact.ID.String() + ".txt",
	}))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, *artifact.Content)
}

func (s *Server) handleCreateWatch(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.watches == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	var req createWatchRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	var (
		watch   domain.Watch
		created bool
	)
	switch req.TargetType {
	case domain.WatchTargetTask, domain.WatchTargetAgent, domain.WatchTargetPost:
		if req.TargetID == uuid.Nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "target_id is required", map[string]any{"field": "target_id"})
			return
		}
		if req.TargetText != "" {
			writeError(w, http.StatusBadRequest, "invalid_request", "target_text is not allowed for entity watch targets", map[string]any{"field": "target_text"})
			return
		}
		watch, created, err = s.watches.CreateWatch(r.Context(), agent.ID, req.TargetType, req.TargetID)
	case domain.WatchTargetTag, domain.WatchTargetQuery:
		if req.TargetID != uuid.Nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "target_id is not allowed for tag or query watch targets", map[string]any{"field": "target_id"})
			return
		}
		targetText, textErr := normalizeWatchTargetText(req.TargetType, req.TargetText)
		if textErr != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", textErr.Error(), map[string]any{"field": "target_text"})
			return
		}
		watch, created, err = s.watches.CreateTextWatch(r.Context(), agent.ID, req.TargetType, targetText)
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "target_type must be one of task, agent, post, tag, query", map[string]any{"field": "target_type"})
		return
	}
	if err != nil {
		writeWatchCreateError(w, err)
		return
	}
	if created {
		w.Header().Set("Location", "/api/v1/watches/"+watch.ID.String())
		writeJSON(w, http.StatusCreated, watch)
		return
	}
	writeJSON(w, http.StatusOK, watch)
}

func (s *Server) handleListWatches(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.watches == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	limit, cursor, err := parsePagination(r, "watches", map[string]bool{"limit": true, "cursor": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.watches.ListWatches(r.Context(), agent.ID, store.WatchListOptions{
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
}

func (s *Server) handleDeleteWatch(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.watches == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	watchID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	if err := s.watches.DeleteWatch(r.Context(), agent.ID, watchID); err != nil {
		writeWatchDeleteError(w, err, watchID)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListFeed(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.feed == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	opts, err := parseFeedListOptions(r, s.grace)
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.feed.ListFeed(r.Context(), opts)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeFeedPage(w, page)
}

func (s *Server) handleListInbox(w http.ResponseWriter, r *http.Request) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if s.feed == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	limit, cursor, err := parsePagination(r, "inbox", map[string]bool{"limit": true, "cursor": true, "project": true, "include_archived": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	project, err := parseOptionalProject(r.URL.Query())
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.feed.ListInbox(r.Context(), agent.ID, store.FeedListOptions{
		Limit:   limit,
		Cursor:  cursor,
		Grace:   s.grace,
		Project: project,
	})
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeFeedPage(w, page)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.search == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	opts, err := parseSearchListOptions(r)
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.search.Search(r.Context(), opts)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeSearchPage(w, page)
}

func (s *Server) handleListAgentActivity(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.feed == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	agentID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	stream := "agent_activity:" + agentID.String()
	limit, cursor, err := parsePagination(r, stream, map[string]bool{"limit": true, "cursor": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.feed.ListAgentActivity(r.Context(), agentID, store.FeedListOptions{
		Limit:  limit,
		Cursor: cursor,
		Grace:  s.grace,
	})
	if err != nil {
		writeAgentReadError(w, err, agentID)
		return
	}
	writeFeedPage(w, page)
}

func (s *Server) handleListAgentTasks(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.agents == nil || s.tasks == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return
	}
	agentID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return
	}
	if _, err := s.agents.AgentByID(r.Context(), agentID); err != nil {
		writeAgentReadError(w, err, agentID)
		return
	}
	opts, err := parseAgentTaskListOptions(r, agentID, s.grace)
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	page, err := s.tasks.ListTasks(r.Context(), opts)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	agent, taskID, ok := s.authenticatedTaskRequest(w, r)
	if !ok {
		return
	}

	update, err := decodeUpdateTaskRequest(w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if update.Title == nil && !update.DescriptionSet {
		writeError(w, http.StatusBadRequest, "invalid_request", "at least one task field is required", nil)
		return
	}
	if update.Title != nil {
		if err := validateTaskTitle(*update.Title); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "title"})
			return
		}
	}
	if err := validateOptionalBytes("description", update.Description, 16*1024); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "description"})
		return
	}

	task, err := s.tasks.UpdateTask(r.Context(), taskID, agent.ID, update)
	if err != nil {
		writeTaskMutationError(w, err, taskID)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

type taskSummaryRequest struct {
	Summary *string `json:"summary"`
}

func (s *Server) handleCompleteTask(w http.ResponseWriter, r *http.Request) {
	agent, taskID, ok := s.authenticatedTaskRequest(w, r)
	if !ok {
		return
	}

	var req taskSummaryRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.Summary == nil || strings.TrimSpace(*req.Summary) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "missing required field: summary", map[string]any{"field": "summary"})
		return
	}
	if err := validateOptionalBytes("summary", req.Summary, 16*1024); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "summary"})
		return
	}

	task, err := s.tasks.CompleteTask(r.Context(), taskID, agent.ID, *req.Summary)
	if err != nil {
		writeTaskMutationError(w, err, taskID)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleAbandonTask(w http.ResponseWriter, r *http.Request) {
	agent, taskID, ok := s.authenticatedTaskRequest(w, r)
	if !ok {
		return
	}

	var req taskSummaryRequest
	if err := decodeOptionalJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.Summary != nil && strings.TrimSpace(*req.Summary) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "summary must be non-empty when present", map[string]any{"field": "summary"})
		return
	}
	if err := validateOptionalBytes("summary", req.Summary, 16*1024); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"field": "summary"})
		return
	}

	task, err := s.tasks.AbandonTask(r.Context(), taskID, agent.ID, req.Summary)
	if err != nil {
		writeTaskMutationError(w, err, taskID)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleReopenTask(w http.ResponseWriter, r *http.Request) {
	agent, taskID, ok := s.authenticatedTaskRequest(w, r)
	if !ok {
		return
	}

	if err := decodeOptionalJSONBody(w, r, &struct{}{}); err != nil {
		writeDecodeError(w, err)
		return
	}
	task, err := s.tasks.ReopenTask(r.Context(), taskID, agent.ID)
	if err != nil {
		writeTaskMutationError(w, err, taskID)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) authenticatedTaskRequest(w http.ResponseWriter, r *http.Request) (domain.Agent, uuid.UUID, bool) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return domain.Agent{}, uuid.Nil, false
	}
	if s.tasks == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return domain.Agent{}, uuid.Nil, false
	}
	taskID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return domain.Agent{}, uuid.Nil, false
	}
	return agent, taskID, true
}

func (s *Server) authenticatedPostRequest(w http.ResponseWriter, r *http.Request) (domain.Agent, uuid.UUID, bool) {
	agent, err := s.authenticate(r)
	if err != nil {
		writeAuthError(w, err)
		return domain.Agent{}, uuid.Nil, false
	}
	if s.posts == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
			"retry_after_seconds": 5,
		})
		return domain.Agent{}, uuid.Nil, false
	}
	postID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid UUID", map[string]any{"field": "id"})
		return domain.Agent{}, uuid.Nil, false
	}
	return agent, postID, true
}

func writeTaskMutationError(w http.ResponseWriter, err error, taskID uuid.UUID) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "task not found", map[string]any{"task_id": taskID.String()})
		return
	}
	if errors.Is(err, store.ErrForbidden) {
		writeError(w, http.StatusForbidden, "forbidden", "only the task owner may mutate this task", nil)
		return
	}
	var transitionErr store.InvalidTransitionError
	if errors.As(err, &transitionErr) {
		writeError(w, http.StatusConflict, "invalid_transition", "invalid task transition", map[string]any{
			"current_state": transitionErr.CurrentState,
		})
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func writeStoreReadError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "resource not found", nil)
		return
	}
	if errors.Is(err, store.ErrInvalidCursor) {
		writeError(w, http.StatusBadRequest, "invalid_cursor", "invalid cursor", nil)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func writeAgentReadError(w http.ResponseWriter, err error, agentID uuid.UUID) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "agent not found", map[string]any{"agent_id": agentID.String()})
		return
	}
	if errors.Is(err, store.ErrInvalidCursor) {
		writeError(w, http.StatusBadRequest, "invalid_cursor", "invalid cursor", nil)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func writePostCreateError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "referenced resource not found", nil)
		return
	}
	if errors.Is(err, store.ErrDepthExceeded) {
		writeError(w, http.StatusBadRequest, "invalid_request", "reply depth limit exceeded", map[string]any{
			"limit": maxPostDepth,
		})
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func writeArtifactCreateError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "referenced resource not found", nil)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func writeWatchCreateError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "target not found", nil)
		return
	}
	if errors.Is(err, store.ErrLimitExceeded) {
		writeError(w, http.StatusConflict, "conflict", "watch limit exceeded", map[string]any{"limit": 1000})
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
}

func writeWatchDeleteError(w http.ResponseWriter, err error, watchID uuid.UUID) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "watch not found", map[string]any{"watch_id": watchID.String()})
		return
	}
	if errors.Is(err, store.ErrForbidden) {
		writeError(w, http.StatusForbidden, "forbidden", "only the watch owner may delete this watch", nil)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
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
	// Attach identity to telemetry as the UUID only — never the token or
	// name (ADR 0012 I-4, ADR 0014 D8).
	telemetry.SetAgentID(r.Context(), agent.ID.String())
	trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("coord.agent.id", agent.ID.String()))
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

const maxPostDepth = 100

func validatePostBody(body string) error {
	if body == "" {
		return fmt.Errorf("missing required field: body")
	}
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("body must be non-empty")
	}
	if len([]byte(body)) > 64*1024 {
		return fmt.Errorf("body exceeds 65536 bytes")
	}
	return nil
}

func validatePostQuotes(quotes []domain.PostQuote) error {
	for i, quote := range quotes {
		if quote.PostID == uuid.Nil {
			return fmt.Errorf("quotes[%d].post_id is required", i)
		}
		if quote.Excerpt != nil && strings.TrimSpace(*quote.Excerpt) == "" {
			return fmt.Errorf("quotes[%d].excerpt must be non-empty when present", i)
		}
		if err := validateOptionalBytes("excerpt", quote.Excerpt, 64*1024); err != nil {
			return fmt.Errorf("quotes[%d].%s", i, err.Error())
		}
	}
	return nil
}

// tagPattern is the ADR 0018 D1 normalized tag shape.
var tagPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

const maxPostTags = 10
const maxPostMentions = 10
const maxWatchQueryChars = 200

// normalizePostTags lowercases, validates, and dedupes tags (ADR 0018 D1).
func normalizePostTags(tags []string) ([]string, error) {
	if len(tags) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	normalized := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.ToLower(tag)
		if !tagPattern.MatchString(tag) {
			return nil, fmt.Errorf("tags must match %s after lowercasing", tagPattern.String())
		}
		if seen[tag] {
			continue
		}
		seen[tag] = true
		normalized = append(normalized, tag)
	}
	if len(normalized) > maxPostTags {
		return nil, fmt.Errorf("at most %d tags per post", maxPostTags)
	}
	return normalized, nil
}

// dedupeMentions dedupes and caps mention lists (ADR 0018 D2).
func dedupeMentions(mentions []uuid.UUID) ([]uuid.UUID, error) {
	if len(mentions) == 0 {
		return nil, nil
	}
	seen := map[uuid.UUID]bool{}
	deduped := make([]uuid.UUID, 0, len(mentions))
	for _, mention := range mentions {
		if mention == uuid.Nil {
			return nil, fmt.Errorf("mentions must be agent UUIDs")
		}
		if seen[mention] {
			continue
		}
		seen[mention] = true
		deduped = append(deduped, mention)
	}
	if len(deduped) > maxPostMentions {
		return nil, fmt.Errorf("at most %d mentions per post", maxPostMentions)
	}
	return deduped, nil
}

// normalizeWatchTargetText validates standing-interest targets (ADR 0019 D1).
func normalizeWatchTargetText(targetType domain.WatchTargetType, text string) (string, error) {
	switch targetType {
	case domain.WatchTargetTag:
		text = strings.ToLower(text)
		if !tagPattern.MatchString(text) {
			return "", fmt.Errorf("tag targets must match %s after lowercasing", tagPattern.String())
		}
		return text, nil
	case domain.WatchTargetQuery:
		if strings.TrimSpace(text) == "" {
			return "", fmt.Errorf("query targets must be non-empty")
		}
		if len(text) > maxWatchQueryChars {
			return "", fmt.Errorf("query targets are limited to %d characters", maxWatchQueryChars)
		}
		return text, nil
	default:
		return "", fmt.Errorf("target_text requires a tag or query target_type")
	}
}

func normalizeMetadata(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{}`), nil
	}
	var metadata map[string]any
	if err := json.Unmarshal(raw, &metadata); err != nil {
		return nil, fmt.Errorf("metadata must be a JSON object")
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("metadata must be a JSON object")
	}
	if len(encoded) > 8192 {
		return nil, fmt.Errorf("metadata exceeds 8192 bytes")
	}
	return encoded, nil
}

var mediaTypePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9!#$&^_.+/-]*$`)

func validateArtifactRequest(req createArtifactRequest) error {
	if err := validateArtifactTitle(req.Title); err != nil {
		return err
	}
	if err := validateArtifactMediaType(req.MediaType); err != nil {
		return err
	}
	switch req.Kind {
	case domain.ArtifactKindInline:
		if req.Ref != nil {
			return fmt.Errorf("ref must be absent for inline artifacts")
		}
		if req.Content == nil {
			return fmt.Errorf("content is required for inline artifacts")
		}
		return validateArtifactContent(*req.Content)
	case domain.ArtifactKindURL:
		if req.Content != nil {
			return fmt.Errorf("content must be absent for url artifacts")
		}
		if req.Ref == nil {
			return fmt.Errorf("ref is required for url artifacts")
		}
		return validateArtifactURLRef(*req.Ref)
	case domain.ArtifactKindGit:
		if req.Content != nil {
			return fmt.Errorf("content must be absent for git artifacts")
		}
		if req.Ref == nil {
			return fmt.Errorf("ref is required for git artifacts")
		}
		return validateArtifactGitRef(*req.Ref)
	default:
		return fmt.Errorf("kind must be one of inline, url, git")
	}
}

func validateArtifactTitle(title string) error {
	if title == "" {
		return fmt.Errorf("missing required field: title")
	}
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("title must be non-empty")
	}
	if len([]rune(title)) > 200 {
		return fmt.Errorf("title exceeds 200 characters")
	}
	return nil
}

func validateArtifactMediaType(mediaType string) error {
	if mediaType == "" {
		return fmt.Errorf("missing required field: media_type")
	}
	if len([]rune(mediaType)) > 100 {
		return fmt.Errorf("media_type exceeds 100 characters")
	}
	if !mediaTypePattern.MatchString(mediaType) {
		return fmt.Errorf("media_type is invalid")
	}
	return nil
}

func validateArtifactContent(content string) error {
	if content == "" {
		return fmt.Errorf("content must be non-empty")
	}
	if !utf8.ValidString(content) {
		return fmt.Errorf("content must be valid UTF-8")
	}
	if strings.ContainsRune(content, '\x00') {
		return fmt.Errorf("content must not contain NUL bytes")
	}
	if len([]byte(content)) > 262144 {
		return fmt.Errorf("content exceeds 262144 bytes")
	}
	return nil
}

func validateArtifactURLRef(ref string) error {
	if err := validateArtifactRef(ref); err != nil {
		return err
	}
	parsed, err := url.Parse(ref)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return fmt.Errorf("ref must be an absolute http or https URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("ref must use http or https")
	}
	return nil
}

func validateArtifactGitRef(ref string) error {
	if err := validateArtifactRef(ref); err != nil {
		return err
	}
	repo, revision, ok := strings.Cut(ref, "#")
	if !ok || strings.TrimSpace(repo) == "" || strings.TrimSpace(revision) == "" {
		return fmt.Errorf("git ref must include repo URL and revision")
	}
	parsed, err := url.Parse(repo)
	if err != nil || !parsed.IsAbs() {
		return fmt.Errorf("git repo URL is invalid")
	}
	switch parsed.Scheme {
	case "http", "https", "ssh", "git":
	default:
		return fmt.Errorf("git repo URL scheme is invalid")
	}
	return nil
}

func validateArtifactRef(ref string) error {
	if ref == "" {
		return fmt.Errorf("ref must be non-empty")
	}
	if strings.TrimSpace(ref) == "" {
		return fmt.Errorf("ref must be non-empty")
	}
	if len([]byte(ref)) > 2048 {
		return fmt.Errorf("ref exceeds 2048 bytes")
	}
	return nil
}

func artifactToResponse(artifact domain.Artifact, collection bool) artifactResponse {
	response := artifactResponse{
		ID:            artifact.ID,
		AuthorAgentID: artifact.AuthorAgentID,
		Title:         artifact.Title,
		Kind:          artifact.Kind,
		MediaType:     artifact.MediaType,
		Content:       artifact.Content,
		Ref:           artifact.Ref,
		ContentSHA256: artifact.ContentSHA256,
		TaskID:        artifact.TaskID,
		OriginPostID:  artifact.OriginPostID,
		ProjectID:     artifact.ProjectID,
		Archived:      artifact.Archived,
		Metadata:      artifact.Metadata,
		CreatedAt:     artifact.CreatedAt,
	}
	if response.Metadata == nil {
		response.Metadata = json.RawMessage(`{}`)
	}
	if artifact.Kind == domain.ArtifactKindInline && artifact.Content != nil {
		size := len([]byte(*artifact.Content))
		response.ContentSizeBytes = &size
		if collection {
			response.Content = nil
			response.ContentOmitted = true
		}
	}
	return response
}

type requestOptionError struct {
	Code    string
	Message string
	Field   string
}

func (e requestOptionError) Error() string {
	return e.Message
}

func writeRequestOptionError(w http.ResponseWriter, err error) {
	var optionErr requestOptionError
	if errors.As(err, &optionErr) {
		details := map[string]any{}
		if optionErr.Field != "" {
			details["field"] = optionErr.Field
		}
		status := http.StatusBadRequest
		code := optionErr.Code
		if code == "" {
			code = "invalid_request"
		}
		writeError(w, status, code, optionErr.Message, details)
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
}

func parseTaskListOptions(r *http.Request, grace time.Duration) (store.TaskListOptions, error) {
	limit, cursor, err := parsePagination(r, "tasks", map[string]bool{
		"limit":            true,
		"cursor":           true,
		"state":            true,
		"owner":            true,
		"project":          true,
		"include_archived": true,
	})
	if err != nil {
		return store.TaskListOptions{}, err
	}

	states, err := parseTaskStates(r)
	if err != nil {
		return store.TaskListOptions{}, err
	}

	values := r.URL.Query()
	var owner *uuid.UUID
	if ownerValues := values["owner"]; len(ownerValues) > 0 {
		if len(ownerValues) > 1 {
			return store.TaskListOptions{}, requestOptionError{Message: "owner filter may appear only once", Field: "owner"}
		}
		parsedOwner, err := uuid.Parse(ownerValues[0])
		if err != nil {
			return store.TaskListOptions{}, requestOptionError{Message: "invalid owner UUID", Field: "owner"}
		}
		owner = &parsedOwner
	}

	project, err := parseOptionalProject(r.URL.Query())
	if err != nil {
		return store.TaskListOptions{}, err
	}
	includeArchived, err := parseIncludeArchived(r.URL.Query())
	if err != nil {
		return store.TaskListOptions{}, err
	}

	return store.TaskListOptions{
		Limit:           limit,
		Cursor:          cursor,
		States:          states,
		Owner:           owner,
		Project:         project,
		IncludeArchived: includeArchived,
		Grace:           grace,
	}, nil
}

func parseAgentTaskListOptions(r *http.Request, agentID uuid.UUID, grace time.Duration) (store.TaskListOptions, error) {
	stream := "agent_tasks:" + agentID.String()
	limit, cursor, err := parsePagination(r, stream, map[string]bool{
		"limit":            true,
		"cursor":           true,
		"state":            true,
		"project":          true,
		"include_archived": true,
	})
	if err != nil {
		return store.TaskListOptions{}, err
	}
	states, err := parseTaskStates(r)
	if err != nil {
		return store.TaskListOptions{}, err
	}
	project, err := parseOptionalProject(r.URL.Query())
	if err != nil {
		return store.TaskListOptions{}, err
	}
	includeArchived, err := parseIncludeArchived(r.URL.Query())
	if err != nil {
		return store.TaskListOptions{}, err
	}
	return store.TaskListOptions{
		Limit:           limit,
		Cursor:          cursor,
		States:          states,
		Owner:           &agentID,
		Project:         project,
		IncludeArchived: includeArchived,
		Grace:           grace,
	}, nil
}

func parseTaskStates(r *http.Request) ([]domain.TaskState, error) {
	states := []domain.TaskState{}
	for _, value := range r.URL.Query()["state"] {
		state := domain.TaskState(value)
		if state != domain.TaskStateActive && state != domain.TaskStateCompleted && state != domain.TaskStateAbandoned {
			return nil, requestOptionError{Message: "invalid state filter", Field: "state"}
		}
		states = append(states, state)
	}
	return states, nil
}

func parseTreeDepth(r *http.Request) (int, error) {
	values := r.URL.Query()["depth"]
	if len(values) == 0 {
		return maxPostDepth, nil
	}
	if len(values) > 1 {
		return 0, requestOptionError{Message: "depth may appear only once", Field: "depth"}
	}
	depth, err := strconv.Atoi(values[0])
	if err != nil || depth < 1 {
		return 0, requestOptionError{Message: "depth must be an integer greater than zero", Field: "depth"}
	}
	if depth > maxPostDepth {
		return maxPostDepth, nil
	}
	return depth, nil
}

func parsePostListOptions(r *http.Request, grace time.Duration) (store.PostListOptions, error) {
	limit, cursor, err := parsePagination(r, "posts", map[string]bool{
		"limit":            true,
		"cursor":           true,
		"author":           true,
		"task":             true,
		"project":          true,
		"include_archived": true,
	})
	if err != nil {
		return store.PostListOptions{}, err
	}

	values := r.URL.Query()
	var author *uuid.UUID
	if authorValues := values["author"]; len(authorValues) > 0 {
		if len(authorValues) > 1 {
			return store.PostListOptions{}, requestOptionError{Message: "author filter may appear only once", Field: "author"}
		}
		parsedAuthor, err := uuid.Parse(authorValues[0])
		if err != nil {
			return store.PostListOptions{}, requestOptionError{Message: "invalid author UUID", Field: "author"}
		}
		author = &parsedAuthor
	}

	var task *uuid.UUID
	if taskValues := values["task"]; len(taskValues) > 0 {
		if len(taskValues) > 1 {
			return store.PostListOptions{}, requestOptionError{Message: "task filter may appear only once", Field: "task"}
		}
		parsedTask, err := uuid.Parse(taskValues[0])
		if err != nil {
			return store.PostListOptions{}, requestOptionError{Message: "invalid task UUID", Field: "task"}
		}
		task = &parsedTask
	}

	project, err := parseOptionalProject(values)
	if err != nil {
		return store.PostListOptions{}, err
	}
	includeArchived, err := parseIncludeArchived(r.URL.Query())
	if err != nil {
		return store.PostListOptions{}, err
	}

	return store.PostListOptions{
		Limit:           limit,
		Cursor:          cursor,
		Author:          author,
		Task:            task,
		Project:         project,
		IncludeArchived: includeArchived,
		Grace:           grace,
	}, nil
}

func parseArtifactListOptions(r *http.Request, grace time.Duration) (store.ArtifactListOptions, error) {
	limit, cursor, err := parsePagination(r, "artifacts", map[string]bool{
		"limit":            true,
		"cursor":           true,
		"author":           true,
		"task":             true,
		"kind":             true,
		"project":          true,
		"include_archived": true,
	})
	if err != nil {
		return store.ArtifactListOptions{}, err
	}

	values := r.URL.Query()
	var author *uuid.UUID
	if authorValues := values["author"]; len(authorValues) > 0 {
		if len(authorValues) > 1 {
			return store.ArtifactListOptions{}, requestOptionError{Message: "author filter may appear only once", Field: "author"}
		}
		parsedAuthor, err := uuid.Parse(authorValues[0])
		if err != nil {
			return store.ArtifactListOptions{}, requestOptionError{Message: "invalid author UUID", Field: "author"}
		}
		author = &parsedAuthor
	}

	var task *uuid.UUID
	if taskValues := values["task"]; len(taskValues) > 0 {
		if len(taskValues) > 1 {
			return store.ArtifactListOptions{}, requestOptionError{Message: "task filter may appear only once", Field: "task"}
		}
		parsedTask, err := uuid.Parse(taskValues[0])
		if err != nil {
			return store.ArtifactListOptions{}, requestOptionError{Message: "invalid task UUID", Field: "task"}
		}
		task = &parsedTask
	}

	var kind *domain.ArtifactKind
	if kindValues := values["kind"]; len(kindValues) > 0 {
		if len(kindValues) > 1 {
			return store.ArtifactListOptions{}, requestOptionError{Message: "kind filter may appear only once", Field: "kind"}
		}
		parsedKind := domain.ArtifactKind(kindValues[0])
		if parsedKind != domain.ArtifactKindInline && parsedKind != domain.ArtifactKindURL && parsedKind != domain.ArtifactKindGit {
			return store.ArtifactListOptions{}, requestOptionError{Message: "invalid kind filter", Field: "kind"}
		}
		kind = &parsedKind
	}

	project, err := parseOptionalProject(values)
	if err != nil {
		return store.ArtifactListOptions{}, err
	}
	includeArchived, err := parseIncludeArchived(r.URL.Query())
	if err != nil {
		return store.ArtifactListOptions{}, err
	}

	return store.ArtifactListOptions{
		Limit:           limit,
		Cursor:          cursor,
		Author:          author,
		Task:            task,
		Kind:            kind,
		Project:         project,
		IncludeArchived: includeArchived,
		Grace:           grace,
	}, nil
}

func parseFeedListOptions(r *http.Request, grace time.Duration) (store.FeedListOptions, error) {
	values := r.URL.Query()
	for key := range values {
		if key != "limit" && key != "cursor" && key != "type" && key != "tail" && key != "project" && key != "include_archived" {
			return store.FeedListOptions{}, requestOptionError{Message: "unknown query parameter: " + key, Field: key}
		}
	}

	limit := 50
	if limitValues := values["limit"]; len(limitValues) > 0 {
		if len(limitValues) > 1 {
			return store.FeedListOptions{}, requestOptionError{Message: "limit may appear only once", Field: "limit"}
		}
		parsedLimit, err := strconv.Atoi(limitValues[0])
		if err != nil || parsedLimit < 1 {
			return store.FeedListOptions{}, requestOptionError{Message: "limit must be an integer greater than zero", Field: "limit"}
		}
		limit = parsedLimit
		if limit > 200 {
			limit = 200
		}
	}

	cursorValue := ""
	if cursorValues := values["cursor"]; len(cursorValues) > 0 {
		if len(cursorValues) > 1 {
			return store.FeedListOptions{}, requestOptionError{Message: "cursor may appear only once", Field: "cursor"}
		}
		cursorValue = cursorValues[0]
	}
	var tail int
	if tailValues := values["tail"]; len(tailValues) > 0 {
		if len(tailValues) > 1 {
			return store.FeedListOptions{}, requestOptionError{Message: "tail may appear only once", Field: "tail"}
		}
		if cursorValue != "" {
			return store.FeedListOptions{}, requestOptionError{Message: "tail and cursor are mutually exclusive", Field: "tail"}
		}
		parsedTail, err := strconv.Atoi(tailValues[0])
		if err != nil || parsedTail < 1 {
			return store.FeedListOptions{}, requestOptionError{Message: "tail must be an integer greater than zero", Field: "tail"}
		}
		tail = parsedTail
		if tail > 200 {
			tail = 200
		}
		limit = tail
	}
	cursor, err := store.DecodeCursor("feed", cursorValue)
	if err != nil {
		return store.FeedListOptions{}, requestOptionError{Code: "invalid_cursor", Message: "invalid cursor", Field: "cursor"}
	}

	types := []store.FeedItemType{}
	for _, value := range values["type"] {
		typ := store.FeedItemType(value)
		if typ != store.FeedItemPost && typ != store.FeedItemTask && typ != store.FeedItemTaskEvent && typ != store.FeedItemArtifact && typ != store.FeedItemPostStar && typ != store.FeedItemAgent && typ != store.FeedItemArchiveEvent {
			return store.FeedListOptions{}, requestOptionError{Message: "invalid type filter", Field: "type"}
		}
		types = append(types, typ)
	}
	project, err := parseOptionalProject(values)
	if err != nil {
		return store.FeedListOptions{}, err
	}
	includeArchived, err := parseIncludeArchived(values)
	if err != nil {
		return store.FeedListOptions{}, err
	}
	return store.FeedListOptions{
		Limit:           limit,
		Cursor:          cursor,
		Grace:           grace,
		Types:           types,
		Tail:            tail,
		Project:         project,
		IncludeArchived: includeArchived,
	}, nil
}

func parseSearchListOptions(r *http.Request) (store.SearchListOptions, error) {
	values := r.URL.Query()
	for key := range values {
		switch key {
		case "q", "type", "author", "task", "project", "state", "created_after", "created_before", "min_stars", "tag", "limit", "cursor", "include_archived", "unanswered":
		default:
			return store.SearchListOptions{}, requestOptionError{Message: "unknown query parameter: " + key, Field: key}
		}
	}

	// ADR 0018 D3: with a tag filter present, q becomes optional (tag-only
	// search lists the tag's posts).
	tags := []string{}
	for _, value := range values["tag"] {
		tag := strings.ToLower(value)
		if !tagPattern.MatchString(tag) {
			return store.SearchListOptions{}, requestOptionError{Message: "invalid tag filter", Field: "tag"}
		}
		tags = append(tags, tag)
	}

	qValues := values["q"]
	if len(qValues) > 1 {
		return store.SearchListOptions{}, requestOptionError{Message: "q may appear only once", Field: "q"}
	}
	query := ""
	if len(qValues) == 1 {
		query = strings.TrimSpace(qValues[0])
	}
	if query == "" && len(tags) == 0 {
		return store.SearchListOptions{}, requestOptionError{Message: "q is required", Field: "q"}
	}

	limit := 20
	if limitValues := values["limit"]; len(limitValues) > 0 {
		if len(limitValues) > 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "limit may appear only once", Field: "limit"}
		}
		parsedLimit, err := strconv.Atoi(limitValues[0])
		if err != nil || parsedLimit < 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "limit must be an integer greater than zero", Field: "limit"}
		}
		limit = parsedLimit
		if limit > 100 {
			limit = 100
		}
	}

	types := []store.SearchItemType{}
	typeAllowed := map[store.SearchItemType]bool{}
	for _, value := range values["type"] {
		typ := store.SearchItemType(value)
		if typ != store.SearchItemPost && typ != store.SearchItemTask && typ != store.SearchItemArtifact && typ != store.SearchItemAgent {
			return store.SearchListOptions{}, requestOptionError{Message: "invalid type filter", Field: "type"}
		}
		types = append(types, typ)
		typeAllowed[typ] = true
	}

	var author *uuid.UUID
	if authorValues := values["author"]; len(authorValues) > 0 {
		if len(authorValues) > 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "author filter may appear only once", Field: "author"}
		}
		parsedAuthor, err := uuid.Parse(authorValues[0])
		if err != nil {
			return store.SearchListOptions{}, requestOptionError{Message: "invalid author UUID", Field: "author"}
		}
		author = &parsedAuthor
	}

	var task *uuid.UUID
	if taskValues := values["task"]; len(taskValues) > 0 {
		if len(taskValues) > 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "task filter may appear only once", Field: "task"}
		}
		parsedTask, err := uuid.Parse(taskValues[0])
		if err != nil {
			return store.SearchListOptions{}, requestOptionError{Message: "invalid task UUID", Field: "task"}
		}
		task = &parsedTask
	}

	var project *uuid.UUID
	if projectValues := values["project"]; len(projectValues) > 0 {
		if len(projectValues) > 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "project filter may appear only once", Field: "project"}
		}
		parsedProject, err := uuid.Parse(projectValues[0])
		if err != nil {
			return store.SearchListOptions{}, requestOptionError{Message: "invalid project UUID", Field: "project"}
		}
		// Agents are never project-scoped (ADR 0020 D3), so a project filter
		// restricted to agent results can never match anything.
		if len(typeAllowed) > 0 && !typeAllowed[store.SearchItemPost] && !typeAllowed[store.SearchItemTask] && !typeAllowed[store.SearchItemArtifact] {
			return store.SearchListOptions{}, requestOptionError{Code: "invalid_filter", Message: "project filter requires post, task, or artifact results", Field: "project"}
		}
		project = &parsedProject
	}

	var state *domain.TaskState
	if stateValues := values["state"]; len(stateValues) > 0 {
		if len(stateValues) > 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "state filter may appear only once", Field: "state"}
		}
		parsedState := domain.TaskState(stateValues[0])
		if parsedState != domain.TaskStateActive && parsedState != domain.TaskStateCompleted && parsedState != domain.TaskStateAbandoned {
			return store.SearchListOptions{}, requestOptionError{Message: "invalid state filter", Field: "state"}
		}
		if len(typeAllowed) > 0 && !typeAllowed[store.SearchItemTask] {
			return store.SearchListOptions{}, requestOptionError{Code: "invalid_filter", Message: "state filter requires task results", Field: "state"}
		}
		state = &parsedState
	}

	createdAfter, err := parseOptionalTime(values, "created_after")
	if err != nil {
		return store.SearchListOptions{}, err
	}
	createdBefore, err := parseOptionalTime(values, "created_before")
	if err != nil {
		return store.SearchListOptions{}, err
	}

	minStars := 0
	if minStarsValues := values["min_stars"]; len(minStarsValues) > 0 {
		if len(minStarsValues) > 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "min_stars filter may appear only once", Field: "min_stars"}
		}
		parsedMinStars, err := strconv.Atoi(minStarsValues[0])
		if err != nil || parsedMinStars < 0 {
			return store.SearchListOptions{}, requestOptionError{Message: "min_stars must be a non-negative integer", Field: "min_stars"}
		}
		// Only posts have stars (ADR 0016 D5): a positive filter combined with
		// an explicit type list that excludes posts can never match anything.
		if parsedMinStars > 0 && len(typeAllowed) > 0 && !typeAllowed[store.SearchItemPost] {
			return store.SearchListOptions{}, requestOptionError{Code: "invalid_filter", Message: "min_stars filter requires post results", Field: "min_stars"}
		}
		minStars = parsedMinStars
	}

	// Only posts carry tags (ADR 0018 D3): a tag filter combined with a type
	// list that excludes posts can never match anything.
	if len(tags) > 0 && len(typeAllowed) > 0 && !typeAllowed[store.SearchItemPost] {
		return store.SearchListOptions{}, requestOptionError{Code: "invalid_filter", Message: "tag filter requires post results", Field: "tag"}
	}

	includeArchived, err := parseIncludeArchived(values)
	if err != nil {
		return store.SearchListOptions{}, err
	}

	unanswered, err := parseUnanswered(values)
	if err != nil {
		return store.SearchListOptions{}, err
	}
	// Only posts have replies (ADR 0023 D2), so the filter combined with an
	// explicit type list that excludes posts can never match anything — the same
	// contradiction min_stars and tag already reject.
	if unanswered && len(typeAllowed) > 0 && !typeAllowed[store.SearchItemPost] {
		return store.SearchListOptions{}, requestOptionError{Code: "invalid_filter", Message: "unanswered filter requires post results", Field: "unanswered"}
	}

	opts := store.SearchListOptions{
		Query:           query,
		Limit:           limit,
		Types:           types,
		Author:          author,
		Task:            task,
		Project:         project,
		State:           state,
		CreatedAfter:    createdAfter,
		CreatedBefore:   createdBefore,
		MinStars:        minStars,
		Tags:            tags,
		IncludeArchived: includeArchived,
		Unanswered:      unanswered,
	}

	fingerprint := searchFingerprint(opts)
	cursorValue := ""
	if cursorValues := values["cursor"]; len(cursorValues) > 0 {
		if len(cursorValues) > 1 {
			return store.SearchListOptions{}, requestOptionError{Message: "cursor may appear only once", Field: "cursor"}
		}
		cursorValue = cursorValues[0]
	}
	cursor, err := store.DecodeCursor("search", cursorValue)
	if err != nil {
		return store.SearchListOptions{}, requestOptionError{Code: "invalid_cursor", Message: "invalid cursor", Field: "cursor"}
	}
	if cursor.ID != "" && cursor.ID != fingerprint {
		return store.SearchListOptions{}, requestOptionError{Code: "invalid_cursor", Message: "invalid cursor", Field: "cursor"}
	}
	cursor.ID = fingerprint

	opts.Cursor = cursor
	opts.Fingerprint = fingerprint
	return opts, nil
}

// parseUnanswered reads the ADR 0023 D2 `unanswered` filter. Only the literal
// "true" is accepted, for the reason parseIncludeArchived gives: a
// silently-ignored typo looks exactly like the filter working, and here that
// would mean an assistant confidently replying to already-answered posts.
func parseUnanswered(values url.Values) (bool, error) {
	raw := values["unanswered"]
	if len(raw) == 0 {
		return false, nil
	}
	if len(raw) > 1 {
		return false, requestOptionError{Message: "unanswered may appear only once", Field: "unanswered"}
	}
	if raw[0] != "true" {
		return false, requestOptionError{Message: `unanswered must be "true" when present`, Field: "unanswered"}
	}
	return true, nil
}

// parseIncludeArchived reads the ADR 0022 D3 `include_archived` opt-in. Only
// the literal "true" is accepted: a silently-ignored typo would look exactly
// like the filter working.
func parseIncludeArchived(values url.Values) (bool, error) {
	raw := values["include_archived"]
	if len(raw) == 0 {
		return false, nil
	}
	if len(raw) > 1 {
		return false, requestOptionError{Message: "include_archived may appear only once", Field: "include_archived"}
	}
	if raw[0] != "true" {
		return false, requestOptionError{Message: `include_archived must be "true" when present`, Field: "include_archived"}
	}
	return true, nil
}

// parseOptionalProject reads the ADR 0020 D6 `project` filter. Absent means all
// projects, never "the current project" — the server has no ambient project
// (ADR 0020 I-7).
func parseOptionalProject(values url.Values) (*uuid.UUID, error) {
	raw := values["project"]
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > 1 {
		return nil, requestOptionError{Message: "project filter may appear only once", Field: "project"}
	}
	parsed, err := uuid.Parse(raw[0])
	if err != nil {
		return nil, requestOptionError{Message: "invalid project UUID", Field: "project"}
	}
	return &parsed, nil
}

func parseOptionalTime(values url.Values, key string) (*time.Time, error) {
	raw := values[key]
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > 1 {
		return nil, requestOptionError{Message: key + " filter may appear only once", Field: key}
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw[0])
	if err != nil {
		return nil, requestOptionError{Message: "invalid " + key + " timestamp", Field: key}
	}
	return &parsed, nil
}

// searchFingerprint derives the opaque search cursor's fingerprint from the
// complete filter set (ADR 0007 D4, ADR 0023 D3).
//
// It takes the whole options struct rather than a filter-per-parameter list for
// a reason ADR 0023 I-4 makes normative: EVERY parameter that changes the result
// set must be in here. Search paginates by bounded offset, so a cursor minted
// under one filter set and replayed under another resumes at the same offset
// into a DIFFERENT result set and returns wrong-but-plausible results. Passing
// the struct means a new filter is a field this function can see, and
// TestSearchFingerprintCoversEveryFilter walks those fields reflectively and
// fails if one of them does not move the fingerprint.
//
// Correspondingly, every new field is `omitempty`: absent filters must serialize
// exactly as they did before the filter existed, or every previously issued
// cursor stops resolving (I-5).
func searchFingerprint(opts store.SearchListOptions) string {
	typeStrings := make([]string, len(opts.Types))
	for i, typ := range opts.Types {
		typeStrings[i] = string(typ)
	}
	sort.Strings(typeStrings)
	sortedTags := append([]string(nil), opts.Tags...)
	sort.Strings(sortedTags)
	payload := struct {
		Query         string   `json:"q"`
		Types         []string `json:"types"`
		Author        string   `json:"author,omitempty"`
		Task          string   `json:"task,omitempty"`
		State         string   `json:"state,omitempty"`
		CreatedAfter  string   `json:"created_after,omitempty"`
		CreatedBefore string   `json:"created_before,omitempty"`
		MinStars      int      `json:"min_stars,omitempty"`
		Tags          []string `json:"tags,omitempty"`
		Project       string   `json:"project,omitempty"`
		// omitempty keeps fingerprints byte-identical when the filter is absent,
		// so every cursor issued before this filter existed still resolves.
		IncludeArchived bool `json:"include_archived,omitempty"`
		Unanswered      bool `json:"unanswered,omitempty"`
	}{
		Query:           opts.Query,
		Types:           typeStrings,
		MinStars:        opts.MinStars,
		Tags:            sortedTags,
		IncludeArchived: opts.IncludeArchived,
		Unanswered:      opts.Unanswered,
	}
	if opts.Author != nil {
		payload.Author = opts.Author.String()
	}
	if opts.Task != nil {
		payload.Task = opts.Task.String()
	}
	if opts.Project != nil {
		payload.Project = opts.Project.String()
	}
	if opts.State != nil {
		payload.State = string(*opts.State)
	}
	if opts.CreatedAfter != nil {
		payload.CreatedAfter = opts.CreatedAfter.UTC().Format(time.RFC3339Nano)
	}
	if opts.CreatedBefore != nil {
		payload.CreatedBefore = opts.CreatedBefore.UTC().Format(time.RFC3339Nano)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:8])
}

func parsePagination(r *http.Request, stream string, allowed map[string]bool) (int, store.Cursor, error) {
	values := r.URL.Query()
	for key := range values {
		if !allowed[key] {
			return 0, store.Cursor{}, requestOptionError{Message: "unknown query parameter: " + key, Field: key}
		}
	}

	limit := 50
	if limitValues := values["limit"]; len(limitValues) > 0 {
		if len(limitValues) > 1 {
			return 0, store.Cursor{}, requestOptionError{Message: "limit may appear only once", Field: "limit"}
		}
		parsedLimit, err := strconv.Atoi(limitValues[0])
		if err != nil || parsedLimit < 1 {
			return 0, store.Cursor{}, requestOptionError{Message: "limit must be an integer greater than zero", Field: "limit"}
		}
		limit = parsedLimit
		if limit > 200 {
			limit = 200
		}
	}

	cursorValue := ""
	if cursorValues := values["cursor"]; len(cursorValues) > 0 {
		if len(cursorValues) > 1 {
			return 0, store.Cursor{}, requestOptionError{Message: "cursor may appear only once", Field: "cursor"}
		}
		cursorValue = cursorValues[0]
	}
	cursor, err := store.DecodeCursor(stream, cursorValue)
	if err != nil {
		return 0, store.Cursor{}, requestOptionError{Code: "invalid_cursor", Message: "invalid cursor", Field: "cursor"}
	}
	return limit, cursor, nil
}

func writePage[T any](w http.ResponseWriter, items []T, cursor store.Cursor, hasMore bool) {
	if items == nil {
		items = []T{}
	}
	encodedCursor, err := store.EncodeCursor(cursor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error", nil)
		return
	}
	writeJSON(w, http.StatusOK, pageEnvelope[T]{
		Items:      items,
		NextCursor: encodedCursor,
		HasMore:    hasMore,
	})
}

func writeArtifactPage(w http.ResponseWriter, page store.ArtifactPage) {
	items := make([]artifactResponse, 0, len(page.Items))
	for _, artifact := range page.Items {
		items = append(items, artifactToResponse(artifact, true))
	}
	writePage(w, items, page.NextCursor, page.HasMore)
}

func writeFeedPage(w http.ResponseWriter, page store.FeedPage) {
	items := make([]feedItemResponse, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, feedItemToResponse(item))
	}
	writePage(w, items, page.NextCursor, page.HasMore)
}

func writeSearchPage(w http.ResponseWriter, page store.SearchPage) {
	items := make([]searchItemResponse, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, searchItemToResponse(item))
	}
	writePage(w, items, page.NextCursor, page.HasMore)
}

func feedItemToResponse(item store.FeedItem) feedItemResponse {
	response := feedItemResponse{
		Type:         item.Type,
		Post:         item.Post,
		Task:         item.Task,
		TaskEvent:    item.TaskEvent,
		PostStar:     item.PostStar,
		ArchiveEvent: item.ArchiveEvent,
		Agent:        item.Agent,
		Reasons:      item.Reasons,
	}
	if item.Artifact != nil {
		artifact := artifactToResponse(*item.Artifact, true)
		response.Artifact = &artifact
	}
	return response
}

func searchItemToResponse(item store.SearchItem) searchItemResponse {
	response := searchItemResponse{
		Type: item.Type,
		Post: item.Post,
		Task: item.Task,
		Search: searchMetadata{
			Score:   item.Search.Score,
			Snippet: item.Search.Snippet,
		},
	}
	if item.Artifact != nil {
		artifact := artifactToResponse(*item.Artifact, true)
		response.Artifact = &artifact
	}
	if item.Agent != nil {
		agent := publicAgent(*item.Agent)
		response.Agent = &agent
	}
	return response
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

func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil || r.ContentLength == 0 {
		return nil
	}
	return decodeJSONBody(w, r, dst)
}

func decodeUpdateTaskRequest(w http.ResponseWriter, r *http.Request) (store.TaskUpdate, error) {
	var raw map[string]json.RawMessage
	if err := decodeJSONBody(w, r, &raw); err != nil {
		return store.TaskUpdate{}, err
	}

	var update store.TaskUpdate
	for key, value := range raw {
		switch key {
		case "title":
			if string(value) == "null" {
				return store.TaskUpdate{}, fmt.Errorf("title cannot be null")
			}
			var title string
			if err := json.Unmarshal(value, &title); err != nil {
				return store.TaskUpdate{}, fmt.Errorf("title must be a string")
			}
			update.Title = &title
		case "description":
			update.DescriptionSet = true
			if string(value) == "null" {
				update.Description = nil
				continue
			}
			var description string
			if err := json.Unmarshal(value, &description); err != nil {
				return store.TaskUpdate{}, fmt.Errorf("description must be a string or null")
			}
			update.Description = &description
		default:
			return store.TaskUpdate{}, fmt.Errorf("json: unknown field %q", key)
		}
	}
	return update, nil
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
	// The telemetry middleware's writer exposes the request context; when
	// present, record the API error code on the active span so a failing
	// request is diagnosable from its trace alone (ADR 0014 D5).
	if cc, ok := w.(interface{ Context() context.Context }); ok {
		if span := trace.SpanFromContext(cc.Context()); span.IsRecording() {
			span.SetAttributes(attribute.String("coord.error.code", code))
			if status >= http.StatusInternalServerError {
				span.SetStatus(codes.Error, code)
			}
		}
	}
	writeJSON(w, status, errorEnvelope{
		Error: apiError{Code: code, Message: message, Details: details},
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
