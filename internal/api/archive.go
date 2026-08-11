package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

// maxArchiveDetailBytes matches the summary cap (ADR 0012 §6).
const maxArchiveDetailBytes = 16 * 1024

type archiveRequest struct {
	Detail string `json:"detail"`
}

// handleArchive builds the archive/unarchive handler for one target type.
//
// Status contract mirrors star/unstar (ADR 0016 D3): 201 when state changed, 200
// on a no-op. The body is the derived ARCHIVE STATUS, never the raw event — a
// no-op unarchive on a never-archived target has no event row to return, and
// status is what callers act on. That is also what gets stored as the
// idempotency replay body.
func (s *Server) handleArchive(targetType domain.ArchiveTargetType, archived bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		agent, err := s.authenticate(r)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		if s.archive == nil {
			writeArchiveUnavailable(w)
			return
		}
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid id", map[string]any{"field": "id"})
			return
		}

		var detail *string
		if r.ContentLength != 0 {
			var req archiveRequest
			if err := decodeJSONBody(w, r, &req); err != nil {
				writeDecodeError(w, err)
				return
			}
			if trimmed := strings.TrimSpace(req.Detail); trimmed != "" {
				if len(trimmed) > maxArchiveDetailBytes {
					writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "detail exceeds the maximum length",
						map[string]any{"field": "detail", "limit": maxArchiveDetailBytes})
					return
				}
				detail = &trimmed
			}
		}

		status, changed, err := s.archive.SetArchive(r.Context(), agent.ID, targetType, id, archived, detail)
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "not_found", "target not found", nil)
			return
		case errors.Is(err, store.ErrForbidden):
			// ADR 0022 D5: authority is the author, the owning task's owner, the
			// same human principal, or a delegate holding a curation grant.
			writeError(w, http.StatusForbidden, "forbidden",
				"you may curate only your own content, content on a task you own, or content delegated to you by a curation grant", nil)
			return
		case err != nil:
			writeStoreReadError(w, err)
			return
		}
		if changed {
			writeJSON(w, http.StatusCreated, status)
			return
		}
		writeJSON(w, http.StatusOK, status)
	}
}

type createGrantRequest struct {
	GranteeAgentID uuid.UUID  `json:"grantee_agent_id"`
	ProjectID      *uuid.UUID `json:"project_id"`
}

// handleCreateCurationGrant delegates the caller's own curation authority.
//
// A USER token issues a user-level grant (covering every agent bound to that
// user, which is the useful granularity); an AGENT token issues a grant for that
// agent alone, so content predating users is not excluded from delegation.
//
// This is delegation, not a role: no grant confers authority the grantor did not
// already hold (ADR 0022 I-12).
func (s *Server) handleCreateCurationGrant(w http.ResponseWriter, r *http.Request) {
	if s.archive == nil {
		writeArchiveUnavailable(w)
		return
	}
	grantor, err := s.resolveGrantor(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	var req createGrantRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.GranteeAgentID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "grantee_agent_id is required", map[string]any{"field": "grantee_agent_id"})
		return
	}

	grant, created, err := s.archive.CreateCurationGrant(r.Context(), grantor, req.GranteeAgentID, req.ProjectID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "grantee agent or project not found", nil)
		return
	case errors.Is(err, store.ErrLimitExceeded):
		writeError(w, http.StatusConflict, "conflict", "curation grant limit exceeded", map[string]any{"limit": 100})
		return
	case err != nil:
		writeStoreReadError(w, err)
		return
	}
	if created {
		w.Header().Set("Location", "/api/v1/curation-grants/"+grant.ID.String())
		writeJSON(w, http.StatusCreated, grant)
		return
	}
	writeJSON(w, http.StatusOK, grant)
}

// handleListCurationGrants lists grants issued by the caller, or — with
// ?grantee= — grants held by an agent. A curator reads its own grants to know
// what it may curate and to fail closed otherwise.
func (s *Server) handleListCurationGrants(w http.ResponseWriter, r *http.Request) {
	if s.archive == nil {
		writeArchiveUnavailable(w)
		return
	}
	values := r.URL.Query()
	for key := range values {
		if key != "grantee" && key != "mine" {
			writeError(w, http.StatusBadRequest, "invalid_request", "unknown query parameter: "+key, map[string]any{"field": key})
			return
		}
	}

	var grantee *uuid.UUID
	if raw := values["grantee"]; len(raw) > 0 {
		if len(raw) > 1 {
			writeError(w, http.StatusBadRequest, "invalid_request", "grantee may appear only once", map[string]any{"field": "grantee"})
			return
		}
		parsed, err := uuid.Parse(raw[0])
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid grantee UUID", map[string]any{"field": "grantee"})
			return
		}
		grantee = &parsed
	}

	var grantor *store.GrantorRef
	if grantee == nil {
		resolved, err := s.resolveGrantor(r)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		grantor = &resolved
	} else if _, err := s.authenticate(r); err != nil {
		writeAuthError(w, err)
		return
	}

	grants, err := s.archive.ListCurationGrants(r.Context(), grantor, grantee)
	if err != nil {
		writeStoreReadError(w, err)
		return
	}
	writePage(w, grants, store.Cursor{Stream: "curation_grants"}, false)
}

// handleDeleteCurationGrant revokes a grant. DELETE is correct here and wrong
// for unarchive: a grant is revocable configuration with no seq and no feed
// visibility (ADR 0006 D4), whereas an archive event is immutable history.
func (s *Server) handleDeleteCurationGrant(w http.ResponseWriter, r *http.Request) {
	if s.archive == nil {
		writeArchiveUnavailable(w)
		return
	}
	grantor, err := s.resolveGrantor(r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid grant id", map[string]any{"field": "id"})
		return
	}
	if err := s.archive.DeleteCurationGrant(r.Context(), grantor, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "grant not found", nil)
			return
		}
		writeStoreReadError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resolveGrantor accepts either credential class.
//
// Note that grant CREATION is wrapped in the idempotency middleware, which
// authenticates with the agent parser (keys are scoped (agent_id, key), ADR 0011
// D1), so a user token never reaches this function on that route. That is fine
// and deliberate: an agent bound to a user delegates AS that user below, so one
// grant still covers every identity the human owns.
func (s *Server) resolveGrantor(r *http.Request) (store.GrantorRef, error) {
	if s.users != nil {
		if user, err := s.authenticateUser(r); err == nil {
			id := user.ID
			return store.GrantorRef{UserID: &id}, nil
		}
	}
	agent, err := s.authenticate(r)
	if err != nil {
		return store.GrantorRef{}, err
	}
	// An agent bound to a user delegates as that user, so one grant covers every
	// identity the human owns rather than just this session's agent.
	if agent.UserID != nil {
		id := *agent.UserID
		return store.GrantorRef{UserID: &id}, nil
	}
	id := agent.ID
	return store.GrantorRef{AgentID: &id}, nil
}

func writeArchiveUnavailable(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "unavailable", "database unavailable", map[string]any{
		"retry_after_seconds": 5,
	})
}
