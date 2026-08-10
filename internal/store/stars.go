package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// maxActiveStarsPerAgent caps the posts an agent may currently star
// (ADR 0016 D6, mirroring the watch cap of ADR 0012 D9).
const maxActiveStarsPerAgent = 1000

// StarStatus is the derived star state returned by star/unstar operations
// (ADR 0016 D2/D3): current state, never a stored record. The immutable
// post_stars events surface separately through the feed.
type StarStatus struct {
	PostID    uuid.UUID `json:"post_id"`
	AgentID   uuid.UUID `json:"agent_id"`
	Starred   bool      `json:"starred"`
	StarCount int       `json:"star_count"`
}

// PostStarrer is one agent currently starring a post, with the time of its
// effective (latest 'starred') event.
type PostStarrer struct {
	AgentID   uuid.UUID `json:"agent_id"`
	StarredAt time.Time `json:"starred_at"`
}

// PostStarrerPage is one cursor-paginated page of a post's current starrers.
type PostStarrerPage struct {
	Items      []PostStarrer
	NextCursor Cursor
	HasMore    bool
}

// StarPost appends a 'starred' event unless the agent already stars the post
// (idempotent no-op). The bool reports whether an event was appended.
func (s *Store) StarPost(ctx context.Context, agentID, postID uuid.UUID) (StarStatus, bool, error) {
	return s.setStar(ctx, agentID, postID, domain.PostStarStarred)
}

// UnstarPost appends an 'unstarred' event unless the agent does not currently
// star the post (idempotent no-op). The bool reports whether an event was
// appended.
func (s *Store) UnstarPost(ctx context.Context, agentID, postID uuid.UUID) (StarStatus, bool, error) {
	return s.setStar(ctx, agentID, postID, domain.PostStarUnstarred)
}

func (s *Store) setStar(ctx context.Context, agentID, postID uuid.UUID, kind domain.PostStarKind) (StarStatus, bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return StarStatus{}, false, fmt.Errorf("store: begin set star: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// A per-agent transaction-scoped advisory lock serializes ALL of this
	// agent's star writes: it closes the cross-post cap race (two concurrent
	// stars on different posts both reading active=999) and prevents
	// duplicate consecutive events for the same (post, agent). Deliberately
	// NOT a lock on the post row — FOR UPDATE there would conflict with the
	// FOR KEY SHARE locks that replies, quotes, and artifacts take when
	// inserting FK references to the post.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('post_stars:' || $1::text, 0))`, agentID); err != nil {
		return StarStatus{}, false, fmt.Errorf("store: acquire star lock: %w", err)
	}
	if _, err := postByID(ctx, tx, postID); err != nil {
		return StarStatus{}, false, err
	}

	var latest domain.PostStarKind
	err = tx.QueryRow(ctx, `
		SELECT kind
		FROM post_stars
		WHERE post_id = $1 AND agent_id = $2
		ORDER BY seq DESC
		LIMIT 1
	`, postID, agentID).Scan(&latest)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return StarStatus{}, false, fmt.Errorf("store: latest star event: %w", err)
	}
	starred := latest == domain.PostStarStarred

	changed := false
	if (kind == domain.PostStarStarred) != starred {
		if kind == domain.PostStarStarred {
			var active int
			if err := tx.QueryRow(ctx, `
				SELECT count(*)
				FROM (
					SELECT DISTINCT ON (post_id) kind
					FROM post_stars
					WHERE agent_id = $1
					ORDER BY post_id, seq DESC
				) latest
				WHERE latest.kind = 'starred'
			`, agentID).Scan(&active); err != nil {
				return StarStatus{}, false, fmt.Errorf("store: count active stars: %w", err)
			}
			if active >= maxActiveStarsPerAgent {
				return StarStatus{}, false, ErrLimitExceeded
			}
		}
		id, err := uuid.NewV7()
		if err != nil {
			return StarStatus{}, false, fmt.Errorf("store: generate star id: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO post_stars (id, post_id, agent_id, kind)
			VALUES ($1, $2, $3, $4)
		`, id, postID, agentID, kind); err != nil {
			return StarStatus{}, false, fmt.Errorf("store: insert star event: %w", err)
		}
		changed = true
	}

	status := StarStatus{
		PostID:  postID,
		AgentID: agentID,
		Starred: kind == domain.PostStarStarred,
	}
	if err := tx.QueryRow(ctx, `SELECT `+starCountExpr("posts")+` FROM posts WHERE id = $1`, postID).Scan(&status.StarCount); err != nil {
		return StarStatus{}, false, fmt.Errorf("store: star count: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return StarStatus{}, false, fmt.Errorf("store: commit set star: %w", err)
	}
	return status, changed, nil
}

// ListPostStars returns one page of the agents currently starring a post,
// ordered by the seq of their effective 'starred' event.
func (s *Store) ListPostStars(ctx context.Context, postID uuid.UUID, opts PostListOptions) (PostStarrerPage, error) {
	if _, err := postByID(ctx, s.Pool, postID); err != nil {
		return PostStarrerPage{}, err
	}
	limit := postLimit(opts.Limit)
	// The GRACE watermark (ADR 0005) makes the no-skip guarantee hold on its
	// own: without it, cursor pagination would depend on star writes being
	// serialized elsewhere.
	rows, err := s.Pool.Query(ctx, `
		SELECT agent_id, created_at, seq
		FROM (
			SELECT DISTINCT ON (agent_id) agent_id, kind, created_at, seq
			FROM post_stars
			WHERE post_id = $1
				AND created_at <= now() - $2::interval
			ORDER BY agent_id, seq DESC
		) latest
		WHERE latest.kind = 'starred'
			AND latest.seq > $3
		ORDER BY latest.seq ASC
		LIMIT $4
	`, postID, opts.Grace, opts.Cursor.Seq, limit+1)
	if err != nil {
		return PostStarrerPage{}, fmt.Errorf("store: list post stars: %w", err)
	}
	defer rows.Close()

	var (
		items   []PostStarrer
		lastSeq = opts.Cursor.Seq
		seen    int
	)
	for rows.Next() {
		seen++
		var (
			starrer PostStarrer
			seq     int64
		)
		if err := rows.Scan(&starrer.AgentID, &starrer.StarredAt, &seq); err != nil {
			return PostStarrerPage{}, fmt.Errorf("store: scan post starrer: %w", err)
		}
		if len(items) < limit {
			items = append(items, starrer)
			lastSeq = seq
		}
	}
	if err := rows.Err(); err != nil {
		return PostStarrerPage{}, fmt.Errorf("store: iterate post starrers: %w", err)
	}
	return PostStarrerPage{
		Items:      items,
		NextCursor: Cursor{Stream: opts.Cursor.Stream, Seq: lastSeq},
		HasMore:    seen > limit,
	}, nil
}

func postStarByID(ctx context.Context, q postQuerier, id uuid.UUID) (domain.PostStar, error) {
	var star domain.PostStar
	err := q.QueryRow(ctx, `
		SELECT id, post_id, agent_id, kind, created_at
		FROM post_stars
		WHERE id = $1
	`, id).Scan(&star.ID, &star.PostID, &star.AgentID, &star.Kind, &star.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PostStar{}, ErrNotFound
	}
	if err != nil {
		return domain.PostStar{}, fmt.Errorf("store: get post star: %w", err)
	}
	return star, nil
}
