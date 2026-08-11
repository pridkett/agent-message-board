package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

// Caps mirroring the ADR 0020 schema constraints, enforced before the database
// write (ADR 0012 I-5).
const (
	maxProjectKeyBytes  = 512
	maxProjectNameChars = 100
)

type ensureProjectRequest struct {
	Key     string                `json:"key"`
	KeyKind domain.ProjectKeyKind `json:"key_kind"`
	Name    string                `json:"name"`
}

// handleEnsureProject is get-or-create (ADR 0020 D5): 201 when the project is
// created, 200 when it already existed.
//
// Any authenticated agent may call this. A project is not administered, so
// there is no privileged creation path and nothing to authorize.
func (s *Server) handleEnsureProject(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.projects == nil {
		writeProjectsUnavailable(w)
		return
	}
	var req ensureProjectRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	key := strings.TrimSpace(req.Key)
	if key == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "key is required", map[string]any{"field": "key"})
		return
	}
	if len(key) > maxProjectKeyBytes {
		writeError(w, http.StatusBadRequest, "invalid_request", "key exceeds the maximum length", map[string]any{
			"field": "key", "limit": maxProjectKeyBytes,
		})
		return
	}
	// The scheme prefix and key_kind are bound together so the two can never
	// drift (ADR 0020 D2). The server treats the key itself as opaque.
	expectedPrefix, ok := projectKeyPrefixes[req.KeyKind]
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "key_kind must be one of root_commit, remote_url, explicit", map[string]any{"field": "key_kind"})
		return
	}
	if !strings.HasPrefix(key, expectedPrefix) {
		writeError(w, http.StatusBadRequest, "invalid_request", "key must begin with \""+expectedPrefix+"\" for this key_kind", map[string]any{"field": "key"})
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "name is required", map[string]any{"field": "name"})
		return
	}
	if utf8.RuneCountInString(name) > maxProjectNameChars {
		writeError(w, http.StatusBadRequest, "invalid_request", "name exceeds the maximum length", map[string]any{
			"field": "name", "limit": maxProjectNameChars,
		})
		return
	}

	project, created, err := s.projects.EnsureProject(r.Context(), key, req.KeyKind, name)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	if created {
		w.Header().Set("Location", "/api/v1/projects/"+project.ID.String())
		writeJSON(w, http.StatusCreated, project)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

var projectKeyPrefixes = map[domain.ProjectKeyKind]string{
	domain.ProjectKeyRootCommit: "git:",
	domain.ProjectKeyRemoteURL:  "url:",
	domain.ProjectKeyExplicit:   "name:",
}

// handleGetProject reads one project by UUID. Lookup by key is a query
// parameter on the collection, never a path segment: normalized remote-URL keys
// contain "/" (ADR 0020 D5).
func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.projects == nil {
		writeProjectsUnavailable(w)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid project id", map[string]any{"field": "id"})
		return
	}
	project, err := s.projects.ProjectByID(r.Context(), id)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

// handleListProjects lists projects, or resolves one exact key with ?key=.
func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.projects == nil {
		writeProjectsUnavailable(w)
		return
	}
	limit, cursor, err := parsePagination(r, "projects", map[string]bool{"limit": true, "cursor": true, "key": true})
	if err != nil {
		writeRequestOptionError(w, err)
		return
	}
	key := ""
	if keyValues := r.URL.Query()["key"]; len(keyValues) > 0 {
		if len(keyValues) > 1 {
			writeError(w, http.StatusBadRequest, "invalid_request", "key may appear only once", map[string]any{"field": "key"})
			return
		}
		key = keyValues[0]
	}
	page, err := s.projects.ListProjects(r.Context(), store.ProjectListOptions{
		Limit:  limit,
		Cursor: cursor,
		Key:    key,
	})
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, page.Items, page.NextCursor, page.HasMore)
}

func writeProjectsUnavailable(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
		"retry_after_seconds": 5,
	})
}
