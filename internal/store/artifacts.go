package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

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
	ProjectID     *uuid.UUID
	Metadata      json.RawMessage
}

// ArtifactListOptions controls cursor-paginated artifact listing.
type ArtifactListOptions struct {
	Limit           int
	Cursor          Cursor
	Grace           time.Duration
	Author          *uuid.UUID
	Task            *uuid.UUID
	Kind            *domain.ArtifactKind
	OriginPostID    *uuid.UUID
	Project         *uuid.UUID
	IncludeArchived bool
}

// ArtifactPage is one cursor-paginated artifact page.
type ArtifactPage struct {
	Items      []domain.Artifact
	NextCursor Cursor
	HasMore    bool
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
		INSERT INTO artifacts (id, author_agent_id, title, kind, media_type, content, ref, content_sha256, task_id, origin_post_id, project_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING `+artifactColumns("artifacts")+`
	`, id, input.AuthorAgentID, input.Title, input.Kind, input.MediaType, input.Content, input.Ref, contentSHA256, input.TaskID, input.OriginPostID, input.ProjectID, metadata).Scan(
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
		&artifact.ProjectID,
		&artifact.Archived,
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

// ListArtifacts returns artifacts in global seq order.
func (s *Store) ListArtifacts(ctx context.Context, opts ArtifactListOptions) (ArtifactPage, error) {
	return s.listArtifacts(ctx, opts)
}

// ListTaskArtifacts returns artifacts associated with a task in seq order.
func (s *Store) ListTaskArtifacts(ctx context.Context, taskID uuid.UUID, opts ArtifactListOptions) (ArtifactPage, error) {
	if _, err := s.TaskByID(ctx, taskID); err != nil {
		return ArtifactPage{}, err
	}
	opts.Task = &taskID
	return s.listArtifacts(ctx, opts)
}

// ListPostArtifacts returns artifacts introduced by a post in seq order.
func (s *Store) ListPostArtifacts(ctx context.Context, postID uuid.UUID, opts ArtifactListOptions) (ArtifactPage, error) {
	if _, err := s.PostByID(ctx, postID); err != nil {
		return ArtifactPage{}, err
	}
	opts.OriginPostID = &postID
	return s.listArtifacts(ctx, opts)
}

func (s *Store) listArtifacts(ctx context.Context, opts ArtifactListOptions) (ArtifactPage, error) {
	limit := artifactLimit(opts.Limit)
	args := []any{opts.Cursor.Seq, opts.Grace, limit + 1}
	conditions := []string{"seq > $1", "created_at <= now() - $2::interval"}
	if opts.Author != nil {
		args = append(args, *opts.Author)
		conditions = append(conditions, fmt.Sprintf("author_agent_id = $%d", len(args)))
	}
	if opts.Task != nil {
		args = append(args, *opts.Task)
		conditions = append(conditions, fmt.Sprintf("task_id = $%d", len(args)))
	}
	if opts.Kind != nil {
		args = append(args, *opts.Kind)
		conditions = append(conditions, fmt.Sprintf("kind = $%d", len(args)))
	}
	if opts.OriginPostID != nil {
		args = append(args, *opts.OriginPostID)
		conditions = append(conditions, fmt.Sprintf("origin_post_id = $%d", len(args)))
	}
	if opts.Project != nil {
		args = append(args, *opts.Project)
		conditions = append(conditions, fmt.Sprintf("project_id = $%d", len(args)))
	}
	if !opts.IncludeArchived {
		conditions = append(conditions, notArchivedExpr("artifact", "artifacts.id"))
	}

	rows, err := s.Pool.Query(ctx, `
		SELECT `+artifactColumnsWithSeq("artifacts")+`
		FROM artifacts
		WHERE `+strings.Join(conditions, " AND ")+`
		ORDER BY seq ASC
		LIMIT $3
	`, args...)
	if err != nil {
		return ArtifactPage{}, fmt.Errorf("store: list artifacts: %w", err)
	}
	return scanArtifactPage(rows, limit, opts.Cursor.Stream, opts.Cursor.Seq)
}

// artifactColumns returns the SELECT list for an artifact read, qualified by the
// given table alias, so a new stored or derived column is added in one place.
//
// The order is positional and must match scanArtifactRows; artifactColumnsWithSeq
// appends seq and must match scanArtifactWithSeq.
func artifactColumns(alias string) string {
	return alias + `.id, ` +
		alias + `.author_agent_id, ` +
		alias + `.title, ` +
		alias + `.kind, ` +
		alias + `.media_type, ` +
		alias + `.content, ` +
		alias + `.ref, ` +
		alias + `.content_sha256, ` +
		alias + `.task_id, ` +
		alias + `.origin_post_id, ` +
		alias + `.project_id, ` +
		archivedExpr("artifact", alias+".id") + `, ` +
		alias + `.metadata, ` +
		alias + `.created_at`
}

// artifactColumnsWithSeq is artifactColumns plus the feed sequence.
func artifactColumnsWithSeq(alias string) string {
	return artifactColumns(alias) + `, ` + alias + `.seq`
}

func artifactByID(ctx context.Context, q artifactQuerier, id uuid.UUID) (domain.Artifact, error) {
	return scanArtifactRows(q.QueryRow(ctx, `
		SELECT `+artifactColumns("artifacts")+`
		FROM artifacts
		WHERE id = $1
	`, id))
}

type artifactQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type artifactScanner interface {
	Scan(dest ...any) error
}

func scanArtifactRows(row artifactScanner) (domain.Artifact, error) {
	var artifact domain.Artifact
	err := row.Scan(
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
		&artifact.ProjectID,
		&artifact.Archived,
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

func scanArtifactWithSeq(row artifactScanner) (domain.Artifact, int64, error) {
	var artifact domain.Artifact
	var seq int64
	err := row.Scan(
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
		&artifact.ProjectID,
		&artifact.Archived,
		&artifact.Metadata,
		&artifact.CreatedAt,
		&seq,
	)
	if err != nil {
		return domain.Artifact{}, 0, fmt.Errorf("store: scan artifact: %w", err)
	}
	if artifact.Metadata == nil {
		artifact.Metadata = json.RawMessage(`{}`)
	}
	return artifact, seq, nil
}

func scanArtifactPage(rows pgx.Rows, limit int, stream string, startSeq int64) (ArtifactPage, error) {
	defer rows.Close()

	var (
		items   []domain.Artifact
		lastSeq = startSeq
		seen    int
	)
	for rows.Next() {
		seen++
		artifact, seq, err := scanArtifactWithSeq(rows)
		if err != nil {
			return ArtifactPage{}, err
		}
		if len(items) < limit {
			items = append(items, artifact)
			lastSeq = seq
		}
	}
	if err := rows.Err(); err != nil {
		return ArtifactPage{}, fmt.Errorf("store: iterate artifacts: %w", err)
	}
	return ArtifactPage{
		Items:      items,
		NextCursor: Cursor{Stream: stream, Seq: lastSeq},
		HasMore:    seen > limit,
	}, nil
}

func artifactLimit(limit int) int {
	if limit < 1 {
		return 50
	}
	return limit
}
