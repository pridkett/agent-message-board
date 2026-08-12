package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

const maxPostDepth = 100

// starCountExpr returns the derived star_count select expression for the
// posts table aliased as alias (ADR 0016 D2): the number of agents whose
// latest post_stars event for the post is 'starred'. Latest-event-wins keeps
// the count correct even though star rows are append-only.
func starCountExpr(alias string) string {
	return `(
		SELECT count(*)
		FROM (
			SELECT DISTINCT ON (ps.agent_id) ps.kind
			FROM post_stars ps
			WHERE ps.post_id = ` + alias + `.id
			ORDER BY ps.agent_id, ps.seq DESC
		) latest
		WHERE latest.kind = 'starred'
	)`
}

// replyCountExpr returns the derived reply_count select expression for the
// posts table aliased as alias (ADR 0023 D1): the number of DIRECT children,
// never the descendant count. "Did anyone respond to this?" is answered by
// direct children, and a subtree size would mean a recursive traversal on every
// post read; callers wanting the subtree already have the tree endpoint.
//
// Derived at read time and never stored (I-1), so no post row changes when a
// reply arrives and ADR 0002 D1's immutability stands. Bounded by the existing
// posts(parent_post_id) index.
func replyCountExpr(alias string) string {
	return `(
		SELECT count(*)
		FROM posts reply
		WHERE reply.parent_post_id = ` + alias + `.id
	)`
}

// postColumns returns the SELECT list for a post, qualified by the given table
// alias. Every post read path builds its projection from here, so a new stored
// or derived column is added in one place rather than in each query.
//
// The order is positional and MUST match scanPostRows. A mismatch is not a
// compile error: it fails at runtime on every post read, and only the
// PostgreSQL-backed integration tests catch it.
func postColumns(alias string) string {
	return alias + `.id, ` +
		alias + `.author_agent_id, ` +
		alias + `.body, ` +
		alias + `.parent_post_id, ` +
		alias + `.root_post_id, ` +
		alias + `.depth, ` +
		alias + `.task_id, ` +
		alias + `.project_id, ` +
		archivedExpr("post", alias+".id") + `, ` +
		alias + `.tags, ` +
		alias + `.mentions, ` +
		alias + `.metadata, ` +
		starCountExpr(alias) + `, ` +
		replyCountExpr(alias) + `, ` +
		alias + `.created_at`
}

// postColumnsWithSeq is postColumns plus the feed sequence, for the paginated
// read paths. Its order MUST match scanPostWithSeq.
func postColumnsWithSeq(alias string) string {
	return postColumns(alias) + `, ` + alias + `.seq`
}

// CreatePostInput describes a post or reply creation request.
type CreatePostInput struct {
	AuthorAgentID uuid.UUID
	Body          string
	ParentPostID  *uuid.UUID
	TaskID        *uuid.UUID
	ProjectID     *uuid.UUID
	Quotes        []domain.PostQuote
	Tags          []string
	Mentions      []uuid.UUID
	Metadata      json.RawMessage
}

// PostListOptions controls cursor-paginated post listing.
type PostListOptions struct {
	PostID  uuid.UUID
	Limit   int
	Cursor  Cursor
	Grace   time.Duration
	Depth   int
	Author  *uuid.UUID
	Task    *uuid.UUID
	Project *uuid.UUID
	// IncludeArchived opts back in on the list surfaces that filter. It is
	// deliberately ignored by ListPostTree and ListPostAncestors, which never
	// filter: removing a mid-chain node would orphan its descendants and break
	// the parent chain clients rebuild the thread from (ADR 0022 I-7).
	IncludeArchived bool
}

// PostPage is one cursor-paginated post page.
type PostPage struct {
	Items      []domain.Post
	NextCursor Cursor
	HasMore    bool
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

	// ADR 0018 D2: mentions must reference existing agents at creation time.
	for _, mention := range input.Mentions {
		if _, err := agentByID(ctx, tx, mention); err != nil {
			return domain.Post{}, err
		}
	}

	metadata := input.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	tags := input.Tags
	if tags == nil {
		tags = []string{}
	}
	mentions := input.Mentions
	if mentions == nil {
		mentions = []uuid.UUID{}
	}

	var post domain.Post
	err = tx.QueryRow(ctx, `
		INSERT INTO posts (id, author_agent_id, body, parent_post_id, root_post_id, depth, task_id, project_id, tags, mentions, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		-- FALSE is the archived slot: a post being created cannot already be
		-- archived, and the literal keeps this scan order identical to the shared
		-- projection so all three post scan sites stay interchangeable.
		RETURNING id, author_agent_id, body, parent_post_id, root_post_id, depth, task_id, project_id, FALSE, tags, mentions, metadata, created_at
	`, postID, input.AuthorAgentID, input.Body, input.ParentPostID, rootPostID, depth, input.TaskID, input.ProjectID, tags, mentions, metadata).Scan(
		&post.ID,
		&post.AuthorAgentID,
		&post.Body,
		&post.ParentPostID,
		&post.RootPostID,
		&post.Depth,
		&post.TaskID,
		&post.ProjectID,
		&post.Archived,
		&post.Tags,
		&post.Mentions,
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
	normalizePostSlices(&post)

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

// ListPosts returns posts in global seq order.
func (s *Store) ListPosts(ctx context.Context, opts PostListOptions) (PostPage, error) {
	limit := postLimit(opts.Limit)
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
	if opts.Project != nil {
		args = append(args, *opts.Project)
		conditions = append(conditions, fmt.Sprintf("project_id = $%d", len(args)))
	}
	if !opts.IncludeArchived {
		conditions = append(conditions, notArchivedExpr("post", "posts.id"))
	}

	rows, err := s.Pool.Query(ctx, `
		SELECT `+postColumnsWithSeq("posts")+`
		FROM posts
		WHERE `+strings.Join(conditions, " AND ")+`
		ORDER BY seq ASC
		LIMIT $3
	`, args...)
	if err != nil {
		return PostPage{}, fmt.Errorf("store: list posts: %w", err)
	}
	return scanPostPage(ctx, s.Pool, rows, limit, opts.Cursor.Stream, opts.Cursor.Seq)
}

// ListPostReplies returns direct child posts in seq order.
func (s *Store) ListPostReplies(ctx context.Context, opts PostListOptions) (PostPage, error) {
	if _, err := postByID(ctx, s.Pool, opts.PostID); err != nil {
		return PostPage{}, err
	}
	limit := postLimit(opts.Limit)
	rows, err := s.Pool.Query(ctx, `
		SELECT `+postColumnsWithSeq("posts")+`
		FROM posts
		WHERE parent_post_id = $1
			AND seq > $2
			AND created_at <= now() - $3::interval
			AND `+repliesArchiveClause(opts)+`
		ORDER BY seq ASC
		LIMIT $4
	`, opts.PostID, opts.Cursor.Seq, opts.Grace, limit+1)
	if err != nil {
		return PostPage{}, fmt.Errorf("store: list post replies: %w", err)
	}
	return scanPostPage(ctx, s.Pool, rows, limit, opts.Cursor.Stream, opts.Cursor.Seq)
}

// ListPostTree returns descendant posts below PostID in seq order.
func (s *Store) ListPostTree(ctx context.Context, opts PostListOptions) (PostPage, error) {
	root, err := postByID(ctx, s.Pool, opts.PostID)
	if err != nil {
		return PostPage{}, err
	}
	limit := postLimit(opts.Limit)
	depth := opts.Depth
	if depth < 1 {
		depth = maxPostDepth
	}
	if depth > maxPostDepth {
		depth = maxPostDepth
	}
	maxAbsoluteDepth := root.Depth + depth
	rows, err := s.Pool.Query(ctx, `
		WITH RECURSIVE descendants AS (
			SELECT id
			FROM posts
			WHERE parent_post_id = $1
				AND depth <= $5
			UNION ALL
			SELECT child.id
			FROM posts child
			JOIN descendants parent ON child.parent_post_id = parent.id
			WHERE child.depth <= $5
		)
		SELECT `+postColumnsWithSeq("post")+`
		FROM posts post
		JOIN descendants ON descendants.id = post.id
		WHERE post.seq > $2
			AND post.created_at <= now() - $3::interval
		ORDER BY post.seq ASC
		LIMIT $4
	`, opts.PostID, opts.Cursor.Seq, opts.Grace, limit+1, maxAbsoluteDepth)
	if err != nil {
		return PostPage{}, fmt.Errorf("store: list post tree: %w", err)
	}
	return scanPostPage(ctx, s.Pool, rows, limit, opts.Cursor.Stream, opts.Cursor.Seq)
}

// ListPostAncestors returns the parent chain from nearest ancestor to root.
func (s *Store) ListPostAncestors(ctx context.Context, id uuid.UUID) ([]domain.Post, error) {
	if _, err := postByID(ctx, s.Pool, id); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `
		WITH RECURSIVE ancestors AS (
			SELECT parent.id, 1 AS ord
			FROM posts child
			JOIN posts parent ON parent.id = child.parent_post_id
			WHERE child.id = $1
			UNION ALL
			SELECT parent.id, ancestors.ord + 1
			FROM ancestors
			JOIN posts child ON child.id = ancestors.id
			JOIN posts parent ON parent.id = child.parent_post_id
		)
		SELECT `+postColumns("post")+`
		FROM posts post
		JOIN ancestors ON ancestors.id = post.id
		ORDER BY ancestors.ord ASC
	`, id)
	if err != nil {
		return nil, fmt.Errorf("store: list post ancestors: %w", err)
	}
	defer rows.Close()

	posts := []domain.Post{}
	for rows.Next() {
		post, err := scanPostRows(rows)
		if err != nil {
			return nil, err
		}
		quotes, err := postQuotes(ctx, s.Pool, post.ID)
		if err != nil {
			return nil, err
		}
		post.Quotes = quotes
		posts = append(posts, post)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate post ancestors: %w", err)
	}
	return posts, nil
}

type postQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type postScanner interface {
	Scan(dest ...any) error
}

func postByIDForUpdate(ctx context.Context, tx postQuerier, id uuid.UUID) (domain.Post, error) {
	// FOR UPDATE cannot lock rows produced by an aggregate subquery, so the
	// star count is selected as a plain expression over post_stars (no lock
	// needed there: star rows are append-only).
	return scanPostRow(tx.QueryRow(ctx, `
		SELECT `+postColumns("posts")+`
		FROM posts
		WHERE id = $1
		FOR UPDATE OF posts
	`, id))
}

func postByID(ctx context.Context, q postQuerier, id uuid.UUID) (domain.Post, error) {
	return scanPostRow(q.QueryRow(ctx, `
		SELECT `+postColumns("posts")+`
		FROM posts
		WHERE id = $1
	`, id))
}

func scanPostRow(row pgx.Row) (domain.Post, error) {
	return scanPostRows(row)
}

func scanPostRows(row postScanner) (domain.Post, error) {
	var post domain.Post
	err := row.Scan(
		&post.ID,
		&post.AuthorAgentID,
		&post.Body,
		&post.ParentPostID,
		&post.RootPostID,
		&post.Depth,
		&post.TaskID,
		&post.ProjectID,
		&post.Archived,
		&post.Tags,
		&post.Mentions,
		&post.Metadata,
		&post.StarCount,
		&post.ReplyCount,
		&post.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Post{}, ErrNotFound
	}
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: get post: %w", err)
	}
	normalizePostSlices(&post)
	return post, nil
}

func normalizePostSlices(post *domain.Post) {
	if post.Tags == nil {
		post.Tags = []string{}
	}
	if post.Mentions == nil {
		post.Mentions = []uuid.UUID{}
	}
	if post.Metadata == nil {
		post.Metadata = json.RawMessage(`{}`)
	}
}

func scanPostPage(ctx context.Context, q postQuerier, rows pgx.Rows, limit int, stream string, startSeq int64) (PostPage, error) {
	defer rows.Close()

	var (
		items   []domain.Post
		lastSeq = startSeq
		seen    int
	)
	for rows.Next() {
		seen++
		post, seq, err := scanPostWithSeq(rows)
		if err != nil {
			return PostPage{}, err
		}
		if len(items) < limit {
			quotes, err := postQuotes(ctx, q, post.ID)
			if err != nil {
				return PostPage{}, err
			}
			post.Quotes = quotes
			items = append(items, post)
			lastSeq = seq
		}
	}
	if err := rows.Err(); err != nil {
		return PostPage{}, fmt.Errorf("store: iterate posts: %w", err)
	}
	return PostPage{
		Items:      items,
		NextCursor: Cursor{Stream: stream, Seq: lastSeq},
		HasMore:    seen > limit,
	}, nil
}

func scanPostWithSeq(row postScanner) (domain.Post, int64, error) {
	var post domain.Post
	var seq int64
	err := row.Scan(
		&post.ID,
		&post.AuthorAgentID,
		&post.Body,
		&post.ParentPostID,
		&post.RootPostID,
		&post.Depth,
		&post.TaskID,
		&post.ProjectID,
		&post.Archived,
		&post.Tags,
		&post.Mentions,
		&post.Metadata,
		&post.StarCount,
		&post.ReplyCount,
		&post.CreatedAt,
		&seq,
	)
	if err != nil {
		return domain.Post{}, 0, fmt.Errorf("store: scan post: %w", err)
	}
	normalizePostSlices(&post)
	return post, seq, nil
}

func postLimit(limit int) int {
	if limit < 1 {
		return 50
	}
	return limit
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

// repliesArchiveClause filters archived replies from the direct-children list.
// The tree and ancestor paths deliberately do NOT use it: filtering a mid-chain
// node there would orphan every descendant below it (ADR 0022 I-7).
func repliesArchiveClause(opts PostListOptions) string {
	if opts.IncludeArchived {
		return "TRUE"
	}
	return notArchivedExpr("post", "posts.id")
}
