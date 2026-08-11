package store

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pridkett/agent-message-board/internal/auth"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// uniqueViolationCode is PostgreSQL's unique_violation SQLSTATE.
const uniqueViolationCode = "23505"

func userColumns(alias string) string {
	return alias + `.id, ` +
		alias + `.handle, ` +
		alias + `.display_name, ` +
		alias + `.token_hash, ` +
		alias + `.created_at`
}

// CreateUser inserts a new human principal (ADR 0021 D1). Plaintext tokens must
// never be passed here — only the hash reaches the database (ADR 0004 I-1).
func (s *Store) CreateUser(ctx context.Context, handle string, displayName *string, tokenHash string) (domain.User, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return domain.User{}, fmt.Errorf("store: generate user id: %w", err)
	}
	user, err := scanUser(s.Pool.QueryRow(ctx, `
		INSERT INTO users (id, handle, display_name, token_hash)
		VALUES ($1, $2, $3, $4)
		RETURNING `+userColumns("users")+`
	`, id, handle, displayName, tokenHash))
	if err != nil {
		// A taken handle is a client error, not a server fault.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
			return domain.User{}, ErrConflict
		}
		return domain.User{}, err
	}
	return user, nil
}

// UserByID retrieves one user by ID.
func (s *Store) UserByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `
		SELECT `+userColumns("users")+`
		FROM users
		WHERE id = $1
	`, id))
}

// UserByHandle retrieves one user by handle.
func (s *Store) UserByHandle(ctx context.Context, handle string) (domain.User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `
		SELECT `+userColumns("users")+`
		FROM users
		WHERE handle = $1
	`, handle))
}

// UserByToken authenticates a user credential. The caller must already have
// established that the token carries the coordu_ prefix (ADR 0021 I-3); this is
// a single indexed hash lookup, the same shape and cost as agent auth.
func (s *Store) UserByToken(ctx context.Context, token string) (domain.User, error) {
	tokenHash := auth.HashToken(token)
	user, err := scanUser(s.Pool.QueryRow(ctx, `
		SELECT `+userColumns("users")+`
		FROM users
		WHERE token_hash = $1
	`, tokenHash))
	if err != nil {
		return domain.User{}, err
	}
	// Constant-time comparison, matching AgentByToken (ADR 0012 I-3).
	if subtle.ConstantTimeCompare([]byte(user.TokenHash), []byte(tokenHash)) != 1 {
		return domain.User{}, ErrNotFound
	}
	return user, nil
}

// RotateUserTokenHash atomically replaces a user's credential (ADR 0004 I-7).
func (s *Store) RotateUserTokenHash(ctx context.Context, id uuid.UUID, tokenHash string) (domain.User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `
		UPDATE users
		SET token_hash = $2
		WHERE id = $1
		RETURNING `+userColumns("users")+`
	`, id, tokenHash))
}

// ListUserAgents returns the agents bound to a user, answering "which
// identities are mine?".
func (s *Store) ListUserAgents(ctx context.Context, userID uuid.UUID) ([]domain.Agent, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, name, user_id, token_hash, created_at
		FROM agents
		WHERE user_id = $1
		ORDER BY created_at ASC, id ASC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list user agents: %w", err)
	}
	defer rows.Close()

	agents := []domain.Agent{}
	for rows.Next() {
		var agent domain.Agent
		if err := rows.Scan(&agent.ID, &agent.Name, &agent.UserID, &agent.TokenHash, &agent.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan user agent: %w", err)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate user agents: %w", err)
	}
	return agents, nil
}

type userScanner interface {
	Scan(dest ...any) error
}

func scanUser(row userScanner) (domain.User, error) {
	var user domain.User
	err := row.Scan(
		&user.ID,
		&user.Handle,
		&user.DisplayName,
		&user.TokenHash,
		&user.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("store: get user: %w", err)
	}
	return user, nil
}
