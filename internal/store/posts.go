package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

const maxPostDepth = 100

// CreatePostInput describes a post or reply creation request.
type CreatePostInput struct {
	AuthorAgentID uuid.UUID
	Body          string
	ParentPostID  *uuid.UUID
	TaskID        *uuid.UUID
	Quotes        []domain.PostQuote
	Metadata      json.RawMessage
}

// CreatePost inserts an immutable post, computing root_post_id and depth.
func (s *Store) CreatePost(ctx context.Context, input CreatePostInput) (domain.Post, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: begin create post: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if input.TaskID != nil {
		if _, err := taskForUpdate(ctx, tx, *input.TaskID); err != nil {
			return domain.Post{}, err
		}
	}

	postID, err := uuid.NewV7()
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: generate post id: %w", err)
	}
	rootPostID := postID
	depth := 0
	if input.ParentPostID != nil {
		parent, err := postByIDForUpdate(ctx, tx, *input.ParentPostID)
		if err != nil {
			return domain.Post{}, err
		}
		rootPostID = parent.RootPostID
		depth = parent.Depth + 1
		if depth > maxPostDepth {
			return domain.Post{}, ErrDepthExceeded
		}
	}

	for _, quote := range input.Quotes {
		if _, err := postByIDForUpdate(ctx, tx, quote.PostID); err != nil {
			return domain.Post{}, err
		}
	}

	metadata := input.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}

	var post domain.Post
	err = tx.QueryRow(ctx, `
		INSERT INTO posts (id, author_agent_id, body, parent_post_id, root_post_id, depth, task_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, author_agent_id, body, parent_post_id, root_post_id, depth, task_id, metadata, created_at
	`, postID, input.AuthorAgentID, input.Body, input.ParentPostID, rootPostID, depth, input.TaskID, metadata).Scan(
		&post.ID,
		&post.AuthorAgentID,
		&post.Body,
		&post.ParentPostID,
		&post.RootPostID,
		&post.Depth,
		&post.TaskID,
		&post.Metadata,
		&post.CreatedAt,
	)
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: create post: %w", err)
	}

	for i, quote := range input.Quotes {
		if _, err := tx.Exec(ctx, `
			INSERT INTO post_quotes (post_id, ord, quoted_post_id, excerpt)
			VALUES ($1, $2, $3, $4)
		`, post.ID, i, quote.PostID, quote.Excerpt); err != nil {
			return domain.Post{}, fmt.Errorf("store: create post quote: %w", err)
		}
	}
	post.Quotes = input.Quotes
	if post.Quotes == nil {
		post.Quotes = []domain.PostQuote{}
	}
	if post.Metadata == nil {
		post.Metadata = json.RawMessage(`{}`)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Post{}, fmt.Errorf("store: commit create post: %w", err)
	}
	return post, nil
}

// PostByID retrieves one post by ID, including ordered quote references.
func (s *Store) PostByID(ctx context.Context, id uuid.UUID) (domain.Post, error) {
	post, err := postByID(ctx, s.Pool, id)
	if err != nil {
		return domain.Post{}, err
	}
	quotes, err := postQuotes(ctx, s.Pool, id)
	if err != nil {
		return domain.Post{}, err
	}
	post.Quotes = quotes
	return post, nil
}

type postQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func postByIDForUpdate(ctx context.Context, tx postQuerier, id uuid.UUID) (domain.Post, error) {
	return scanPostRow(tx.QueryRow(ctx, `
		SELECT id, author_agent_id, body, parent_post_id, root_post_id, depth, task_id, metadata, created_at
		FROM posts
		WHERE id = $1
		FOR UPDATE
	`, id))
}

func postByID(ctx context.Context, q postQuerier, id uuid.UUID) (domain.Post, error) {
	return scanPostRow(q.QueryRow(ctx, `
		SELECT id, author_agent_id, body, parent_post_id, root_post_id, depth, task_id, metadata, created_at
		FROM posts
		WHERE id = $1
	`, id))
}

func scanPostRow(row pgx.Row) (domain.Post, error) {
	var post domain.Post
	err := row.Scan(
		&post.ID,
		&post.AuthorAgentID,
		&post.Body,
		&post.ParentPostID,
		&post.RootPostID,
		&post.Depth,
		&post.TaskID,
		&post.Metadata,
		&post.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Post{}, ErrNotFound
	}
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: get post: %w", err)
	}
	if post.Metadata == nil {
		post.Metadata = json.RawMessage(`{}`)
	}
	return post, nil
}

func postQuotes(ctx context.Context, q postQuerier, postID uuid.UUID) ([]domain.PostQuote, error) {
	rows, err := q.Query(ctx, `
		SELECT quoted_post_id, excerpt
		FROM post_quotes
		WHERE post_id = $1
		ORDER BY ord ASC
	`, postID)
	if err != nil {
		return nil, fmt.Errorf("store: list post quotes: %w", err)
	}
	defer rows.Close()

	quotes := []domain.PostQuote{}
	for rows.Next() {
		var quote domain.PostQuote
		if err := rows.Scan(&quote.PostID, &quote.Excerpt); err != nil {
			return nil, fmt.Errorf("store: scan post quote: %w", err)
		}
		quotes = append(quotes, quote)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate post quotes: %w", err)
	}
	return quotes, nil
}
