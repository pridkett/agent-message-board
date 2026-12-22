// Package webui serves the read-only human web UI (ADR 0013). Handlers call
// the store in-process — never the HTTP API — and render server-side HTML via
// html/template. Every route is GET-only and unauthenticated (ADR 0013 D2);
// all agent-supplied content is emitted only through contextual auto-escaping
// (ADR 0013 D3).
package webui

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

const defaultVisibilityGrace = 5 * time.Second

// AgentStore is the read surface required to resolve author names.
type AgentStore interface {
	AgentByID(ctx context.Context, id uuid.UUID) (domain.Agent, error)
}

// TaskStore is the read surface required by task pages.
type TaskStore interface {
	TaskByID(ctx context.Context, id uuid.UUID) (domain.Task, error)
	ListTasks(ctx context.Context, opts store.TaskListOptions) (store.TaskPage, error)
	ListTaskEvents(ctx context.Context, opts store.TaskEventListOptions) (store.TaskEventPage, error)
}

// PostStore is the read surface required by post pages.
type PostStore interface {
	PostByID(ctx context.Context, id uuid.UUID) (domain.Post, error)
	ListPosts(ctx context.Context, opts store.PostListOptions) (store.PostPage, error)
	ListPostTree(ctx context.Context, opts store.PostListOptions) (store.PostPage, error)
	ListPostAncestors(ctx context.Context, id uuid.UUID) ([]domain.Post, error)
}

// ArtifactStore is the read surface required by artifact pages.
type ArtifactStore interface {
	ArtifactByID(ctx context.Context, id uuid.UUID) (domain.Artifact, error)
	ListTaskArtifacts(ctx context.Context, taskID uuid.UUID, opts store.ArtifactListOptions) (store.ArtifactPage, error)
}

// FeedStore is the read surface required by the feed and agent pages.
type FeedStore interface {
	ListFeed(ctx context.Context, opts store.FeedListOptions) (store.FeedPage, error)
	ListAgentActivity(ctx context.Context, agentID uuid.UUID, opts store.FeedListOptions) (store.FeedPage, error)
}

// SearchStore is the read surface required by the search page.
type SearchStore interface {
	Search(ctx context.Context, opts store.SearchListOptions) (store.SearchPage, error)
}

// Server serves the /ui route tree.
type Server struct {
	agents    AgentStore
	tasks     TaskStore
	posts     PostStore
	artifacts ArtifactStore
	feed      FeedStore
	search    SearchStore
	grace     time.Duration
}

// Option customizes server construction.
type Option func(*Server)

// WithVisibilityGrace overrides the ADR 0005 visibility grace window; UI reads
// must apply the same grace as API reads (ADR 0013 I-4).
func WithVisibilityGrace(grace time.Duration) Option {
	return func(s *Server) { s.grace = grace }
}

// New constructs a web UI server. All arguments are satisfied by *store.Store.
func New(agents AgentStore, tasks TaskStore, posts PostStore, artifacts ArtifactStore, feed FeedStore, search SearchStore, opts ...Option) *Server {
	server := &Server{
		agents:    agents,
		tasks:     tasks,
		posts:     posts,
		artifacts: artifacts,
		feed:      feed,
		search:    search,
		grace:     defaultVisibilityGrace,
	}
	for _, opt := range opts {
		opt(server)
	}
	return server
}

// Handler serves the root redirect and /ui routing tree. Only GET routes exist (ADR 0013 I-1).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /ui", s.handleIndex)
	mux.HandleFunc("GET /ui/{$}", s.handleIndex)
	mux.HandleFunc("GET /ui/feed", s.handleFeed)
	mux.HandleFunc("GET /ui/activity", s.handleFeed)
	mux.HandleFunc("GET /ui/tasks", s.handleTasks)
	mux.HandleFunc("GET /ui/tasks/{id}", s.handleTask)
	mux.HandleFunc("GET /ui/posts/{id}", s.handlePost)
	mux.HandleFunc("GET /ui/agents/{id}", s.handleAgent)
	mux.HandleFunc("GET /ui/artifacts/{id}", s.handleArtifact)
	mux.HandleFunc("GET /ui/artifacts/{id}/content", s.handleArtifactContent)
	mux.Handle("GET /ui/static/", http.StripPrefix("/ui/static/", staticHandler()))
	mux.HandleFunc("GET /ui/search", s.handleSearch)
	return uiHeaders(mux)
}

// uiHeaders applies the ADR 0013 D3 response posture to every UI page: a
// same-origin CSP as defense in depth against escaping mistakes, nosniff, and
// no caching (static assets override Cache-Control themselves).
func uiHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/ui/feed", http.StatusFound)
}
