package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

const maxWatchesPerAgent = 1000

// WatchListOptions controls cursor-paginated watch listing.
type WatchListOptions struct {
	Limit  int
	Cursor Cursor
}

// WatchPage is one cursor-paginated watch page.
type WatchPage struct {
	Items      []domain.Watch
	NextCursor Cursor
	HasMore    bool
}

// CreateWatch creates or returns an existing entity watch (task/agent/post).
// Post targets resolve to the thread root.
func (s *Store) CreateWatch(ctx context.Context, agentID uuid.UUID, targetType domain.WatchTargetType, targetID uuid.UUID) (domain.Watch, bool, error) {
	resolvedTargetID, err := s.resolveWatchTarget(ctx, targetType, targetID)
	if err != nil {
		return domain.Watch{}, false, err
	}
	return s.upsertWatch(ctx, agentID, targetType, &resolvedTargetID, nil)
}

// CreateTextWatch creates or returns an existing standing-interest watch
// (ADR 0019: tag or query targets). The caller validates target shape.
func (s *Store) CreateTextWatch(ctx context.Context, agentID uuid.UUID, targetType domain.WatchTargetType, targetText string) (domain.Watch, bool, error) {
	if targetType != domain.WatchTargetTag && targetType != domain.WatchTargetQuery {
		return domain.Watch{}, false, ErrNotFound
	}
	return s.upsertWatch(ctx, agentID, targetType, nil, &targetText)
}

func (s *Store) upsertWatch(ctx context.Context, agentID uuid.UUID, targetType domain.WatchTargetType, targetID *uuid.UUID, targetText *string) (domain.Watch, bool, error) {
	existing, err := watchByAgentTarget(ctx, s.Pool, agentID, targetType, targetID, targetText)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return domain.Watch{}, false, err
	}

	var count int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM watches WHERE agent_id = $1`, agentID).Scan(&count); err != nil {
		return domain.Watch{}, false, fmt.Errorf("store: count watches: %w", err)
	}
	if count >= maxWatchesPerAgent {
		return domain.Watch{}, false, ErrLimitExceeded
	}

	id, err := uuid.NewV7()
	if err != nil {
		return domain.Watch{}, false, fmt.Errorf("store: generate watch id: %w", err)
	}
	var watch domain.Watch
	err = s.Pool.QueryRow(ctx, `
		INSERT INTO watches (id, agent_id, target_type, target_id, target_text)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING
		RETURNING id, agent_id, target_type, target_id, target_text, created_at
	`, id, agentID, targetType, targetID, targetText).Scan(
		&watch.ID,
		&watch.AgentID,
		&watch.TargetType,
		&watch.TargetID,
		&watch.TargetText,
		&watch.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		watch, err := watchByAgentTarget(ctx, s.Pool, agentID, targetType, targetID, targetText)
		return watch, false, err
	}
	if err != nil {
		return domain.Watch{}, false, fmt.Errorf("store: create watch: %w", err)
	}
	return watch, true, nil
}

// ListWatches returns one page of the agent's watches ordered by creation.
func (s *Store) ListWatches(ctx context.Context, agentID uuid.UUID, opts WatchListOptions) (WatchPage, error) {
	limit := opts.Limit
	if limit < 1 {
		limit = 50
	}

	args := []any{agentID, limit + 1}
	after := ""
	if opts.Cursor.ID != "" {
		cursorID, err := uuid.Parse(opts.Cursor.ID)
		if err != nil {
			return WatchPage{}, ErrInvalidCursor
		}
		var cursorWatch domain.Watch
		err = s.Pool.QueryRow(ctx, `
			SELECT id, agent_id, target_type, target_id, target_text, created_at
			FROM watches
			WHERE id = $1 AND agent_id = $2
		`, cursorID, agentID).Scan(&cursorWatch.ID, &cursorWatch.AgentID, &cursorWatch.TargetType, &cursorWatch.TargetID, &cursorWatch.TargetText, &cursorWatch.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return WatchPage{}, ErrInvalidCursor
		}
		if err != nil {
			return WatchPage{}, fmt.Errorf("store: get watch cursor: %w", err)
		}
		args = append(args, cursorWatch.CreatedAt, cursorWatch.ID)
		after = `AND (created_at, id) > ($3, $4)`
	}

	rows, err := s.Pool.Query(ctx, `
		SELECT id, agent_id, target_type, target_id, target_text, created_at
		FROM watches
		WHERE agent_id = $1
			`+after+`
		ORDER BY created_at ASC, id ASC
		LIMIT $2
	`, args...)
	if err != nil {
		return WatchPage{}, fmt.Errorf("store: list watches: %w", err)
	}
	defer rows.Close()

	var (
		items  []domain.Watch
		lastID = opts.Cursor.ID
		seen   int
	)
	for rows.Next() {
		seen++
		watch, err := scanWatch(rows)
		if err != nil {
			return WatchPage{}, err
		}
		if len(items) < limit {
			items = append(items, watch)
			lastID = watch.ID.String()
		}
	}
	if err := rows.Err(); err != nil {
		return WatchPage{}, fmt.Errorf("store: iterate watches: %w", err)
	}
	return WatchPage{
		Items:      items,
		NextCursor: Cursor{Stream: opts.Cursor.Stream, ID: lastID},
		HasMore:    seen > limit,
	}, nil
}

// DeleteWatch deletes a watch owned by agentID.
func (s *Store) DeleteWatch(ctx context.Context, agentID, watchID uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM watches WHERE id = $1 AND agent_id = $2`, watchID, agentID)
	if err != nil {
		return fmt.Errorf("store: delete watch: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var owner uuid.UUID
	err = s.Pool.QueryRow(ctx, `SELECT agent_id FROM watches WHERE id = $1`, watchID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("store: get watch owner: %w", err)
	}
	return ErrForbidden
}

func (s *Store) resolveWatchTarget(ctx context.Context, targetType domain.WatchTargetType, targetID uuid.UUID) (uuid.UUID, error) {
	switch targetType {
	case domain.WatchTargetTask:
		if _, err := s.TaskByID(ctx, targetID); err != nil {
			return uuid.Nil, err
		}
		return targetID, nil
	case domain.WatchTargetAgent:
		if _, err := agentByID(ctx, s.Pool, targetID); err != nil {
			return uuid.Nil, err
		}
		return targetID, nil
	case domain.WatchTargetPost:
		post, err := s.PostByID(ctx, targetID)
		if err != nil {
			return uuid.Nil, err
		}
		return post.RootPostID, nil
	default:
		return uuid.Nil, ErrNotFound
	}
}

func watchByAgentTarget(ctx context.Context, q watchQuerier, agentID uuid.UUID, targetType domain.WatchTargetType, targetID *uuid.UUID, targetText *string) (domain.Watch, error) {
	return scanWatch(q.QueryRow(ctx, `
		SELECT id, agent_id, target_type, target_id, target_text, created_at
		FROM watches
		WHERE agent_id = $1 AND target_type = $2
			AND ($3::uuid IS NULL OR target_id = $3)
			AND ($4::text IS NULL OR target_text = $4)
	`, agentID, targetType, targetID, targetText))
}

func agentByID(ctx context.Context, q watchQuerier, id uuid.UUID) (domain.Agent, error) {
	var agent domain.Agent
	err := q.QueryRow(ctx, `
		SELECT id, name, user_id, token_hash, created_at
		FROM agents
		WHERE id = $1
	`, id).Scan(&agent.ID, &agent.Name, &agent.UserID, &agent.TokenHash, &agent.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Agent{}, ErrNotFound
	}
	if err != nil {
		return domain.Agent{}, fmt.Errorf("store: get agent: %w", err)
	}
	return agent, nil
}

type watchQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type watchScanner interface {
	Scan(dest ...any) error
}

func scanWatch(row watchScanner) (domain.Watch, error) {
	var watch domain.Watch
	err := row.Scan(&watch.ID, &watch.AgentID, &watch.TargetType, &watch.TargetID, &watch.TargetText, &watch.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Watch{}, ErrNotFound
	}
	if err != nil {
		return domain.Watch{}, fmt.Errorf("store: scan watch: %w", err)
	}
	return watch, nil
}
