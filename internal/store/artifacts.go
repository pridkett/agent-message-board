package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// CreateArtifactInput describes an artifact publication request.
type CreateArtifactInput struct {
	AuthorAgentID uuid.UUID
	Title         string
	Kind          domain.ArtifactKind
	MediaType     string
	Content       *string
	Ref           *string
	TaskID        *uuid.UUID
	OriginPostID  *uuid.UUID
	Metadata      json.RawMessage
}

// CreateArtifact inserts an immutable artifact and computes inline content hash.
func (s *Store) CreateArtifact(ctx context.Context, input CreateArtifactInput) (domain.Artifact, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("store: begin create artifact: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if input.TaskID != nil {
		if _, err := taskForUpdate(ctx, tx, *input.TaskID); err != nil {
			return domain.Artifact{}, err
		}
	}
	if input.OriginPostID != nil {
		if _, err := postByIDForUpdate(ctx, tx, *input.OriginPostID); err != nil {
			return domain.Artifact{}, err
		}
	}

	id, err := uuid.NewV7()
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("store: generate artifact id: %w", err)
	}
	var contentSHA256 *string
	if input.Content != nil {
		sum := sha256.Sum256([]byte(*input.Content))
		encoded := hex.EncodeToString(sum[:])
		contentSHA256 = &encoded
	}
	metadata := input.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}

	var artifact domain.Artifact
	err = tx.QueryRow(ctx, `
		INSERT INTO artifacts (id, author_agent_id, title, kind, media_type, content, ref, content_sha256, task_id, origin_post_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, author_agent_id, title, kind, media_type, content, ref, content_sha256, task_id, origin_post_id, metadata, created_at
	`, id, input.AuthorAgentID, input.Title, input.Kind, input.MediaType, input.Content, input.Ref, contentSHA256, input.TaskID, input.OriginPostID, metadata).Scan(
		&artifact.ID,
		&artifact.AuthorAgentID,
		&artifact.Title,
		&artifact.Kind,
		&artifact.MediaType,
		&artifact.Content,
		&artifact.Ref,
		&artifact.ContentSHA256,
		&artifact.TaskID,
		&artifact.OriginPostID,
		&artifact.Metadata,
		&artifact.CreatedAt,
	)
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("store: create artifact: %w", err)
	}
	if artifact.Metadata == nil {
		artifact.Metadata = json.RawMessage(`{}`)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Artifact{}, fmt.Errorf("store: commit create artifact: %w", err)
	}
	return artifact, nil
}

// ArtifactByID retrieves one artifact by ID.
func (s *Store) ArtifactByID(ctx context.Context, id uuid.UUID) (domain.Artifact, error) {
	return artifactByID(ctx, s.Pool, id)
}

func artifactByID(ctx context.Context, q artifactQuerier, id uuid.UUID) (domain.Artifact, error) {
	var artifact domain.Artifact
	err := q.QueryRow(ctx, `
		SELECT id, author_agent_id, title, kind, media_type, content, ref, content_sha256, task_id, origin_post_id, metadata, created_at
		FROM artifacts
		WHERE id = $1
	`, id).Scan(
		&artifact.ID,
		&artifact.AuthorAgentID,
		&artifact.Title,
		&artifact.Kind,
		&artifact.MediaType,
		&artifact.Content,
		&artifact.Ref,
		&artifact.ContentSHA256,
		&artifact.TaskID,
		&artifact.OriginPostID,
		&artifact.Metadata,
		&artifact.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Artifact{}, ErrNotFound
	}
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("store: get artifact: %w", err)
	}
	if artifact.Metadata == nil {
		artifact.Metadata = json.RawMessage(`{}`)
	}
	return artifact, nil
}

type artifactQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}
