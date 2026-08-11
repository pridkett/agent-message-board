package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// ProjectListOptions controls cursor-paginated project listing.
//
// Projects are not feed-visible (ADR 0020 D4), so there is no seq to page by;
// listing orders by created_at and id, and Key requests one exact row.
type ProjectListOptions struct {
	Limit  int
	Cursor Cursor
	Key    string
}

// ProjectPage is one paginated project page.
type ProjectPage struct {
	Items      []domain.Project
	NextCursor Cursor
	HasMore    bool
}

func projectColumns(alias string) string {
	return alias + `.id, ` +
		alias + `.key, ` +
		alias + `.key_kind, ` +
		alias + `.name, ` +
		alias + `.created_at`
}

// EnsureProject resolves a canonical key to a project, creating it if absent
// (ADR 0020 D5). It reports whether the project was created, so the handler can
// return 201 rather than 200.
//
// Any authenticated agent may do this: a project is not administered, so there
// is no privileged creation path and nothing to authorize (ADR 0020 D5).
func (s *Store) EnsureProject(ctx context.Context, key string, keyKind domain.ProjectKeyKind, name string) (domain.Project, bool, error) {
	if existing, err := s.ProjectByKey(ctx, key); err == nil {
		return existing, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.Project{}, false, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return domain.Project{}, false, fmt.Errorf("store: generate project id: %w", err)
	}

	// ON CONFLICT makes concurrent first-writes converge on one row rather than
	// racing: the loser gets no row back and re-reads the winner's.
	row := s.Pool.QueryRow(ctx, `
		INSERT INTO projects (id, key, key_kind, name)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (key) DO NOTHING
		RETURNING `+projectColumns("projects")+`
	`, id, key, keyKind, name)

	project, err := scanProject(row)
	if errors.Is(err, ErrNotFound) {
		existing, err := s.ProjectByKey(ctx, key)
		if err != nil {
			return domain.Project{}, false, err
		}
		return existing, false, nil
	}
	if err != nil {
		return domain.Project{}, false, err
	}
	return project, true, nil
}

// ProjectByID retrieves one project by ID.
func (s *Store) ProjectByID(ctx context.Context, id uuid.UUID) (domain.Project, error) {
	return scanProject(s.Pool.QueryRow(ctx, `
		SELECT `+projectColumns("projects")+`
		FROM projects
		WHERE id = $1
	`, id))
}

// ProjectByKey retrieves one project by its canonical key.
func (s *Store) ProjectByKey(ctx context.Context, key string) (domain.Project, error) {
	return scanProject(s.Pool.QueryRow(ctx, `
		SELECT `+projectColumns("projects")+`
		FROM projects
		WHERE key = $1
	`, key))
}

// ListProjects returns projects in creation order, or the single project
// matching Key when set.
func (s *Store) ListProjects(ctx context.Context, opts ProjectListOptions) (ProjectPage, error) {
	if opts.Key != "" {
		project, err := s.ProjectByKey(ctx, opts.Key)
		if errors.Is(err, ErrNotFound) {
			return ProjectPage{Items: []domain.Project{}, NextCursor: opts.Cursor}, nil
		}
		if err != nil {
			return ProjectPage{}, err
		}
		return ProjectPage{Items: []domain.Project{project}, NextCursor: opts.Cursor}, nil
	}

	limit := opts.Limit
	if limit < 1 {
		limit = 50
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT `+projectColumns("projects")+`
		FROM projects
		ORDER BY created_at ASC, id ASC
		OFFSET $1
		LIMIT $2
	`, opts.Cursor.Seq, limit+1)
	if err != nil {
		return ProjectPage{}, fmt.Errorf("store: list projects: %w", err)
	}
	defer rows.Close()

	items := []domain.Project{}
	seen := 0
	for rows.Next() {
		seen++
		project, err := scanProject(rows)
		if err != nil {
			return ProjectPage{}, err
		}
		if len(items) < limit {
			items = append(items, project)
		}
	}
	if err := rows.Err(); err != nil {
		return ProjectPage{}, fmt.Errorf("store: iterate projects: %w", err)
	}
	// Projects have no seq, so the cursor carries a plain offset.
	next := Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))}
	return ProjectPage{Items: items, NextCursor: next, HasMore: seen > limit}, nil
}

type projectScanner interface {
	Scan(dest ...any) error
}

func scanProject(row projectScanner) (domain.Project, error) {
	var project domain.Project
	err := row.Scan(
		&project.ID,
		&project.Key,
		&project.KeyKind,
		&project.Name,
		&project.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Project{}, ErrNotFound
	}
	if err != nil {
		return domain.Project{}, fmt.Errorf("store: get project: %w", err)
	}
	return project, nil
}

// ProjectExists reports whether a project ID resolves, for filter validation.
func (s *Store) ProjectExists(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id = $1)`, id).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("store: project exists: %w", err)
	}
	return exists, nil
}
