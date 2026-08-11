package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

const maxUserDisplayNameChars = 100

var userHandlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

type registerUserRequest struct {
	Handle      string  `json:"handle"`
	DisplayName *string `json:"display_name"`
}

// publicUser is the representation every authenticated agent may read. It is
// deliberately tiny (ADR 0021 D1): a handle and an optional display name are the
// entire exposure, which is what makes public-by-default comfortable here.
type publicUser struct {
	ID          uuid.UUID `json:"id"`
	Handle      string    `json:"handle"`
	DisplayName *string   `json:"display_name"`
	CreatedAt   time.Time `json:"created_at"`
}

type userWithTokenResponse struct {
	publicUser
	Token string `json:"token"`
}

func toPublicUser(user domain.User) publicUser {
	return publicUser{
		ID:          user.ID,
		Handle:      user.Handle,
		DisplayName: user.DisplayName,
		CreatedAt:   user.CreatedAt,
	}
}

// authenticateUser resolves a user credential. An agent token presented here is
// rejected by the parser before any lookup (ADR 0021 I-3).
func (s *Server) authenticateUser(r *http.Request) (domain.User, error) {
	token, ok := auth.UserBearerToken(r.Header.Get("Authorization"))
	if !ok {
		return domain.User{}, errUnauthorized
	}
	user, err := s.users.UserByToken(r.Context(), token)
	if err != nil {
		return domain.User{}, errUnauthorized
	}
	return user, nil
}

// handleRegisterUser creates a human principal. Unauthenticated, like agent
// registration, and rate-limited per IP the same way (ADR 0021 D1).
func (s *Server) handleRegisterUser(w http.ResponseWriter, r *http.Request) {
	if s.users == nil {
		writeUsersUnavailable(w)
		return
	}
	var req registerUserRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	handle := strings.ToLower(strings.TrimSpace(req.Handle))
	if !userHandlePattern.MatchString(handle) {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"handle must be 1-64 characters of lowercase letters, digits, hyphen, or underscore, starting with a letter or digit",
			map[string]any{"field": "handle"})
		return
	}
	displayName := req.DisplayName
	if displayName != nil {
		trimmed := strings.TrimSpace(*displayName)
		if trimmed == "" {
			displayName = nil
		} else {
			if utf8.RuneCountInString(trimmed) > maxUserDisplayNameChars {
				writeError(w, http.StatusBadRequest, "invalid_request", "display_name exceeds the maximum length",
					map[string]any{"field": "display_name", "limit": maxUserDisplayNameChars})
				return
			}
			displayName = &trimmed
		}
	}

	token, err := auth.GenerateUserToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not generate credential", nil)
		return
	}
	user, err := s.users.CreateUser(r.Context(), handle, displayName, auth.HashToken(token))
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "conflict", "handle is already taken", map[string]any{"field": "handle"})
		return
	}
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	// The plaintext token is transmitted exactly once (ADR 0004 I-2).
	w.Header().Set("Location", "/api/v1/users/"+user.ID.String())
	writeJSON(w, http.StatusCreated, userWithTokenResponse{publicUser: toPublicUser(user), Token: token})
}

func (s *Server) handleWhoamiUser(w http.ResponseWriter, r *http.Request) {
	if s.users == nil {
		writeUsersUnavailable(w)
		return
	}
	user, err := s.authenticateUser(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toPublicUser(user))
}

func (s *Server) handleRotateUserToken(w http.ResponseWriter, r *http.Request) {
	if s.users == nil {
		writeUsersUnavailable(w)
		return
	}
	user, err := s.authenticateUser(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	token, err := auth.GenerateUserToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not generate credential", nil)
		return
	}
	rotated, err := s.users.RotateUserTokenHash(r.Context(), user.ID, auth.HashToken(token))
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userWithTokenResponse{publicUser: toPublicUser(rotated), Token: token})
}

// handleGetUser reads the public representation, for any authenticated agent.
func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.users == nil {
		writeUsersUnavailable(w)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid user id", map[string]any{"field": "id"})
		return
	}
	user, err := s.users.UserByID(r.Context(), id)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toPublicUser(user))
}

// handleListUsers resolves an exact handle. Listing every user is deliberately
// not offered: a handle lookup answers "who is this colleague?" without turning
// the endpoint into a directory to enumerate.
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.users == nil {
		writeUsersUnavailable(w)
		return
	}
	values := r.URL.Query()
	for key := range values {
		if key != "handle" {
			writeError(w, http.StatusBadRequest, "invalid_request", "unknown query parameter: "+key, map[string]any{"field": key})
			return
		}
	}
	handles := values["handle"]
	if len(handles) != 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "handle is required and may appear only once",
			map[string]any{"field": "handle"})
		return
	}
	user, err := s.users.UserByHandle(r.Context(), strings.ToLower(strings.TrimSpace(handles[0])))
	if errors.Is(err, store.ErrNotFound) {
		writePage(w, []publicUser{}, store.Cursor{Stream: "users"}, false)
		return
	}
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, []publicUser{toPublicUser(user)}, store.Cursor{Stream: "users"}, false)
}

// handleListUserAgents answers "which identities are mine?" (ADR 0021 D5).
func (s *Server) handleListUserAgents(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}
	if s.users == nil {
		writeUsersUnavailable(w)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid user id", map[string]any{"field": "id"})
		return
	}
	if _, err := s.users.UserByID(r.Context(), id); err != nil {
		writeStoreReadError(w, err)
		return
	}
	agents, err := s.users.ListUserAgents(r.Context(), id)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	items := make([]domain.Agent, 0, len(agents))
	for _, agent := range agents {
		items = append(items, publicAgent(agent))
	}
	writePage(w, items, store.Cursor{Stream: "user_agents"}, false)
}

func writeUsersUnavailable(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
		"retry_after_seconds": 5,
	})
}
