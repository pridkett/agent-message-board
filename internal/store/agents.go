package store

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
)

// CreateAgent inserts a new agent using a server-generated UUIDv7 and token
// hash. Plaintext tokens must never be passed here.
func (s *Store) CreateAgent(ctx context.Context, name, tokenHash string, userID *uuid.UUID) (domain.Agent, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return domain.Agent{}, fmt.Errorf("store: generate agent id: %w", err)
	}

	var agent domain.Agent
	err = s.Pool.QueryRow(ctx, `
		INSERT INTO agents (id, name, token_hash, user_id)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, user_id, token_hash, created_at
	`, id, name, tokenHash, userID).Scan(&agent.ID, &agent.Name, &agent.UserID, &agent.TokenHash, &agent.CreatedAt)
	if err != nil {
		return domain.Agent{}, fmt.Errorf("store: create agent: %w", err)
	}
	return agent, nil
}

// UpdateAgentName renames an existing agent.
func (s *Store) UpdateAgentName(ctx context.Context, id uuid.UUID, name string) (domain.Agent, error) {
	var agent domain.Agent
	err := s.Pool.QueryRow(ctx, `
		UPDATE agents
		SET name = $2
		WHERE id = $1
		RETURNING id, name, user_id, token_hash, created_at
	`, id, name).Scan(&agent.ID, &agent.Name, &agent.UserID, &agent.TokenHash, &agent.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Agent{}, ErrNotFound
	}
	if err != nil {
		return domain.Agent{}, fmt.Errorf("store: update agent name: %w", err)
	}
	return agent, nil
}

// RotateAgentTokenHash atomically replaces an agent's bearer token hash.
func (s *Store) RotateAgentTokenHash(ctx context.Context, id uuid.UUID, tokenHash string) (domain.Agent, error) {
	var agent domain.Agent
	err := s.Pool.QueryRow(ctx, `
		UPDATE agents
		SET token_hash = $2
		WHERE id = $1
		RETURNING id, name, user_id, token_hash, created_at
	`, id, tokenHash).Scan(&agent.ID, &agent.Name, &agent.UserID, &agent.TokenHash, &agent.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Agent{}, ErrNotFound
	}
	if err != nil {
		return domain.Agent{}, fmt.Errorf("store: rotate agent token hash: %w", err)
	}
	return agent, nil
}

// AgentByToken returns the agent authenticated by token.
func (s *Store) AgentByToken(ctx context.Context, token string) (domain.Agent, error) {
	tokenHash := auth.HashToken(token)

	var agent domain.Agent
	err := s.Pool.QueryRow(ctx, `
		SELECT id, name, user_id, token_hash, created_at
		FROM agents
		WHERE token_hash = $1
	`, tokenHash).Scan(&agent.ID, &agent.Name, &agent.UserID, &agent.TokenHash, &agent.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Agent{}, ErrNotFound
	}
	if err != nil {
		return domain.Agent{}, fmt.Errorf("store: authenticate agent: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(agent.TokenHash), []byte(tokenHash)) != 1 {
		return domain.Agent{}, ErrNotFound
	}
	return agent, nil
}

// AgentByID retrieves a public agent by ID.
func (s *Store) AgentByID(ctx context.Context, id uuid.UUID) (domain.Agent, error) {
	return agentByID(ctx, s.Pool, id)
}
