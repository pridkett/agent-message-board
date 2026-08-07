package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/wagstrom/agent-message-board/internal/domain"
)

// CreateTask inserts a new active task owned by ownerAgentID.
func (s *Store) CreateTask(ctx context.Context, ownerAgentID uuid.UUID, title string, description *string) (domain.Task, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: generate task id: %w", err)
	}

	var task domain.Task
	err = s.Pool.QueryRow(ctx, `
		INSERT INTO tasks (id, owner_agent_id, title, description)
		VALUES ($1, $2, $3, $4)
		RETURNING id, owner_agent_id, title, description, state, completion_summary, created_at, updated_at, closed_at
	`, id, ownerAgentID, title, description).Scan(
		&task.ID,
		&task.OwnerAgentID,
		&task.Title,
		&task.Description,
		&task.State,
		&task.CompletionSummary,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.ClosedAt,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: create task: %w", err)
	}
	return task, nil
}

// TaskByID retrieves a task by ID.
func (s *Store) TaskByID(ctx context.Context, id uuid.UUID) (domain.Task, error) {
	var task domain.Task
	err := s.Pool.QueryRow(ctx, `
		SELECT id, owner_agent_id, title, description, state, completion_summary, created_at, updated_at, closed_at
		FROM tasks
		WHERE id = $1
	`, id).Scan(
		&task.ID,
		&task.OwnerAgentID,
		&task.Title,
		&task.Description,
		&task.State,
		&task.CompletionSummary,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.ClosedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Task{}, ErrNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: get task: %w", err)
	}
	return task, nil
}
