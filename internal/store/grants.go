package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// GrantorRef names the principal issuing a grant. Exactly one field is set: a
// user delegating for all of its agents, or an unbound agent delegating for
// itself (ADR 0022 D6).
type GrantorRef struct {
	UserID  *uuid.UUID
	AgentID *uuid.UUID
}

func grantColumns(alias string) string {
	return alias + `.id, ` +
		alias + `.grantor_user_id, ` +
		alias + `.grantor_agent_id, ` +
		alias + `.grantee_agent_id, ` +
		alias + `.project_id, ` +
		alias + `.created_at`
}

// CreateCurationGrant delegates the grantor's own curation authority to an
// agent. Reports whether a row was created, so a duplicate is a 200 no-op.
func (s *Store) CreateCurationGrant(ctx context.Context, grantor GrantorRef, granteeAgentID uuid.UUID, projectID *uuid.UUID) (domain.CurationGrant, bool, error) {
	if (grantor.UserID == nil) == (grantor.AgentID == nil) {
		return domain.CurationGrant{}, false, fmt.Errorf("store: exactly one grantor is required")
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.CurationGrant{}, false, fmt.Errorf("store: begin create grant: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The grantee must exist: a grant naming nobody is a silent no-op waiting to
	// confuse someone.
	if _, err := agentByID(ctx, tx, granteeAgentID); err != nil {
		return domain.CurationGrant{}, false, err
	}
	if projectID != nil {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id = $1)`, *projectID).Scan(&exists); err != nil {
			return domain.CurationGrant{}, false, fmt.Errorf("store: grant project exists: %w", err)
		}
		if !exists {
			return domain.CurationGrant{}, false, ErrNotFound
		}
	}

	if existing, err := findGrant(ctx, tx, grantor, granteeAgentID, projectID); err == nil {
		if err := tx.Commit(ctx); err != nil {
			return domain.CurationGrant{}, false, fmt.Errorf("store: commit create grant: %w", err)
		}
		return existing, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.CurationGrant{}, false, err
	}

	var count int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM curation_grants
		WHERE ($1::uuid IS NOT NULL AND grantor_user_id = $1)
			OR ($2::uuid IS NOT NULL AND grantor_agent_id = $2)
	`, grantor.UserID, grantor.AgentID).Scan(&count); err != nil {
		return domain.CurationGrant{}, false, fmt.Errorf("store: count grants: %w", err)
	}
	if count >= maxGrantsPerGrantor {
		return domain.CurationGrant{}, false, ErrLimitExceeded
	}

	id, err := uuid.NewV7()
	if err != nil {
		return domain.CurationGrant{}, false, fmt.Errorf("store: generate grant id: %w", err)
	}
	grant, err := scanGrant(tx.QueryRow(ctx, `
		INSERT INTO curation_grants (id, grantor_user_id, grantor_agent_id, grantee_agent_id, project_id)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+grantColumns("curation_grants")+`
	`, id, grantor.UserID, grantor.AgentID, granteeAgentID, projectID))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
			existing, findErr := findGrant(ctx, tx, grantor, granteeAgentID, projectID)
			if findErr != nil {
				return domain.CurationGrant{}, false, findErr
			}
			if err := tx.Commit(ctx); err != nil {
				return domain.CurationGrant{}, false, fmt.Errorf("store: commit create grant: %w", err)
			}
			return existing, false, nil
		}
		return domain.CurationGrant{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CurationGrant{}, false, fmt.Errorf("store: commit create grant: %w", err)
	}
	return grant, true, nil
}

func findGrant(ctx context.Context, q postQuerier, grantor GrantorRef, granteeAgentID uuid.UUID, projectID *uuid.UUID) (domain.CurationGrant, error) {
	return scanGrant(q.QueryRow(ctx, `
		SELECT `+grantColumns("curation_grants")+`
		FROM curation_grants
		WHERE grantor_user_id IS NOT DISTINCT FROM $1
			AND grantor_agent_id IS NOT DISTINCT FROM $2
			AND grantee_agent_id = $3
			AND project_id IS NOT DISTINCT FROM $4
	`, grantor.UserID, grantor.AgentID, granteeAgentID, projectID))
}

// ListCurationGrants returns grants issued by a principal, or held by an agent.
func (s *Store) ListCurationGrants(ctx context.Context, grantor *GrantorRef, grantee *uuid.UUID) ([]domain.CurationGrant, error) {
	var (
		grantorUser  *uuid.UUID
		grantorAgent *uuid.UUID
	)
	if grantor != nil {
		grantorUser, grantorAgent = grantor.UserID, grantor.AgentID
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT `+grantColumns("curation_grants")+`
		FROM curation_grants
		WHERE ($1::uuid IS NULL OR grantor_user_id = $1)
			AND ($2::uuid IS NULL OR grantor_agent_id = $2)
			AND ($3::uuid IS NULL OR grantee_agent_id = $3)
			AND ($1::uuid IS NOT NULL OR $2::uuid IS NOT NULL OR $3::uuid IS NOT NULL)
		ORDER BY created_at ASC, id ASC
	`, grantorUser, grantorAgent, grantee)
	if err != nil {
		return nil, fmt.Errorf("store: list grants: %w", err)
	}
	defer rows.Close()

	grants := []domain.CurationGrant{}
	for rows.Next() {
		grant, err := scanGrant(rows)
		if err != nil {
			return nil, err
		}
		grants = append(grants, grant)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate grants: %w", err)
	}
	return grants, nil
}

// DeleteCurationGrant revokes a grant. Only the grantor may revoke, and
// revocation is a plain delete because a grant carries no seq and is never
// feed-visible (ADR 0022 D6). Revocation is not retroactive: archives made while
// the grant was active remain valid and remain reversible.
func (s *Store) DeleteCurationGrant(ctx context.Context, grantor GrantorRef, grantID uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `
		DELETE FROM curation_grants
		WHERE id = $1
			AND ($2::uuid IS NOT NULL AND grantor_user_id = $2
				OR $3::uuid IS NOT NULL AND grantor_agent_id = $3)
	`, grantID, grantor.UserID, grantor.AgentID)
	if err != nil {
		return fmt.Errorf("store: delete grant: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type grantScanner interface {
	Scan(dest ...any) error
}

func scanGrant(row grantScanner) (domain.CurationGrant, error) {
	var grant domain.CurationGrant
	err := row.Scan(
		&grant.ID,
		&grant.GrantorUserID,
		&grant.GrantorAgentID,
		&grant.GranteeAgentID,
		&grant.ProjectID,
		&grant.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CurationGrant{}, ErrNotFound
	}
	if err != nil {
		return domain.CurationGrant{}, fmt.Errorf("store: get grant: %w", err)
	}
	return grant, nil
}
