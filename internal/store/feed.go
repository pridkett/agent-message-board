package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// FeedItemType identifies the payload carried by a feed item.
type FeedItemType string

const (
	FeedItemPost      FeedItemType = "post"
	FeedItemTask      FeedItemType = "task"
	FeedItemTaskEvent FeedItemType = "task_event"
	FeedItemArtifact  FeedItemType = "artifact"
	FeedItemPostStar  FeedItemType = "post_star"
	FeedItemAgent     FeedItemType = "agent"
	// FeedItemArchiveEvent carries both archive and unarchive events (ADR 0022
	// D2). It is how an agent whose cursor has already passed a post learns the
	// post was later archived, so it is never itself filtered.
	FeedItemArchiveEvent FeedItemType = "archive_event"
)

// FeedListOptions controls cursor-paginated global feed listing.
type FeedListOptions struct {
	Limit  int
	Cursor Cursor
	Grace  time.Duration
	Types  []FeedItemType
	Tail   int
	// IncludeArchived opts back in to archived content on the surfaces that
	// filter it. It is meaningful only on the tail (cold-start) path: forward
	// cursor pagination never filters, because that would be skipping, which
	// ADR 0005 I-2 forbids.
	IncludeArchived bool
	// Project narrows the stream to one project (ADR 0020 D6). Nil means all
	// projects — never "the current project", since the server has no ambient
	// project and a narrowing default would make cross-project discovery the
	// harder path (ADR 0020 I-7).
	Project *uuid.UUID
}

// FeedItem is one canonical payload in the global activity stream. Reasons
// is populated only on inbox reads (ADR 0019 D3): every relevance rule the
// item matched.
type FeedItem struct {
	Type         FeedItemType
	Post         *domain.Post
	Task         *domain.Task
	TaskEvent    *domain.TaskEvent
	Artifact     *domain.Artifact
	PostStar     *domain.PostStar
	Agent        *domain.Agent
	ArchiveEvent *domain.ArchiveEvent
	Reasons      []string
}

// FeedPage is one cursor-paginated global feed page.
type FeedPage struct {
	Items      []FeedItem
	NextCursor Cursor
	HasMore    bool
}

type feedRow struct {
	Type    FeedItemType
	ID      uuid.UUID
	Seq     int64
	Reasons []string
}

// ListFeed returns interleaved feed-visible rows in global seq order.
func (s *Store) ListFeed(ctx context.Context, opts FeedListOptions) (FeedPage, error) {
	limit := opts.Limit
	if limit < 1 {
		limit = 50
	}
	if opts.Tail > 0 {
		return s.listFeedTail(ctx, opts, limit)
	}
	rows, err := s.queryFeedRows(ctx, opts, limit+1, false)
	if err != nil {
		return FeedPage{}, err
	}
	return s.hydrateFeedPage(ctx, rows, limit, opts.Cursor.Stream, opts.Cursor.Seq)
}

// ListInbox returns the authenticated agent's relevance-filtered feed view.
func (s *Store) ListInbox(ctx context.Context, agentID uuid.UUID, opts FeedListOptions) (FeedPage, error) {
	limit := opts.Limit
	if limit < 1 {
		limit = 50
	}
	rows, err := s.queryInboxRows(ctx, agentID, opts, limit+1)
	if err != nil {
		return FeedPage{}, err
	}
	return s.hydrateFeedPage(ctx, rows, limit, opts.Cursor.Stream, opts.Cursor.Seq)
}

// ListAgentActivity returns feed-visible rows authored or actioned by an agent.
func (s *Store) ListAgentActivity(ctx context.Context, agentID uuid.UUID, opts FeedListOptions) (FeedPage, error) {
	if _, err := s.AgentByID(ctx, agentID); err != nil {
		return FeedPage{}, err
	}
	limit := opts.Limit
	if limit < 1 {
		limit = 50
	}
	rows, err := s.queryAgentActivityRows(ctx, agentID, opts, limit+1)
	if err != nil {
		return FeedPage{}, err
	}
	return s.hydrateFeedPage(ctx, rows, limit, opts.Cursor.Stream, opts.Cursor.Seq)
}

func (s *Store) listFeedTail(ctx context.Context, opts FeedListOptions, limit int) (FeedPage, error) {
	rows, err := s.queryFeedRows(ctx, opts, limit, true)
	if err != nil {
		return FeedPage{}, err
	}
	reverseRows(rows)
	var lastSeq int64
	if len(rows) > 0 {
		lastSeq = rows[len(rows)-1].Seq
	}
	items, err := s.hydrateFeedItems(ctx, rows)
	if err != nil {
		return FeedPage{}, err
	}
	return FeedPage{
		Items:      items,
		NextCursor: Cursor{Stream: opts.Cursor.Stream, Seq: lastSeq},
		HasMore:    false,
	}, nil
}

func (s *Store) queryFeedRows(ctx context.Context, opts FeedListOptions, limit int, descending bool) ([]feedRow, error) {
	types := feedTypes(opts.Types)
	typeAllowed := make(map[FeedItemType]bool, len(types))
	for _, typ := range types {
		typeAllowed[typ] = true
	}

	// Args are assembled before the UNION branches because each branch needs the
	// project placeholder index, which depends on whether a cursor arg is present.
	order := "ASC"
	cursorClause := "TRUE"
	args := []any{opts.Grace, limit}
	if descending {
		order = "DESC"
	} else {
		cursorClause = "seq > $3"
		args = append(args, opts.Cursor.Seq)
	}

	// ADR 0020 D6: an optional narrowing filter. It is emphatically not a
	// visibility boundary (ADR 0020 I-1) — it only restricts what this one query
	// returns, and its absence means all projects.
	project := func(string) string { return "" }
	if opts.Project != nil {
		args = append(args, *opts.Project)
		idx := len(args)
		project = func(pred string) string { return fmt.Sprintf(pred, idx) }
	}

	// ADR 0022 D3, the central decision of that ADR. "The feed" is two different
	// operations sharing one name:
	//
	//   descending == true   the --tail cold start. No cursor is involved (tail
	//                        and cursor are mutually exclusive), so this is a
	//                        QUERY and can be filtered like any other.
	//   descending == false  forward cursor continuation. This is the stream
	//                        ADR 0005 I-2 guarantees, and filtering it IS
	//                        skipping. It must never be filtered.
	//
	// Archival targets old content, which by construction sits behind any active
	// cursor, so filtering only the query surface delivers the intended behavior
	// while leaving ADR 0005 I-2 completely untouched.
	//
	// This keys off `descending` rather than opts.Tail deliberately: they
	// coincide today, but `descending` is the parameter this builder actually
	// receives, and getting the gate backwards silently violates I-2 on the
	// forward stream, which no cheap test would catch.
	excludeArchived := descending && !opts.IncludeArchived
	archived := func(pred string) string {
		if !excludeArchived {
			return ""
		}
		return pred
	}
	where := func(clauses ...string) string {
		kept := make([]string, 0, len(clauses))
		for _, clause := range clauses {
			if clause != "" {
				kept = append(kept, clause)
			}
		}
		if len(kept) == 0 {
			return ""
		}
		return " WHERE " + strings.Join(kept, " AND ")
	}

	var selects []string
	if typeAllowed[FeedItemTask] {
		selects = append(selects, `SELECT 'task' AS item_type, id, seq, created_at FROM tasks`+
			where(project(`project_id = $%d`), archived(notArchivedExpr("task", "tasks.id"))))
	}
	if typeAllowed[FeedItemPost] {
		selects = append(selects, `SELECT 'post' AS item_type, id, seq, created_at FROM posts`+
			where(project(`project_id = $%d`), archived(notArchivedExpr("post", "posts.id"))))
	}
	if typeAllowed[FeedItemTaskEvent] {
		// Subordinate rows inherit their parent's project AND its archive state:
		// otherwise archiving a task would leave its event trail visible in the
		// tail while the task itself vanished.
		selects = append(selects, `SELECT 'task_event' AS item_type, id, seq, created_at FROM task_events`+
			where(
				project(`EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_events.task_id AND t.project_id = $%d)`),
				archived(notArchivedExpr("task", "task_events.task_id"))))
	}
	if typeAllowed[FeedItemArtifact] {
		selects = append(selects, `SELECT 'artifact' AS item_type, id, seq, created_at FROM artifacts`+
			where(project(`project_id = $%d`), archived(notArchivedExpr("artifact", "artifacts.id"))))
	}
	if typeAllowed[FeedItemPostStar] {
		selects = append(selects, `SELECT 'post_star' AS item_type, id, seq, created_at FROM post_stars`+
			where(
				project(`EXISTS (SELECT 1 FROM posts p WHERE p.id = post_stars.post_id AND p.project_id = $%d)`),
				archived(notArchivedExpr("post", "post_stars.post_id"))))
	}
	if typeAllowed[FeedItemAgent] {
		// Agents are never project-scoped (ADR 0020 D3): the same agent works
		// across repositories, so a project filter excludes agent items entirely
		// rather than matching them all. Agents are also not archivable.
		selects = append(selects, `SELECT 'agent' AS item_type, id, seq, created_at FROM agents`+
			where(project(`FALSE AND $%d IS NOT NULL`)))
	}
	if typeAllowed[FeedItemArchiveEvent] {
		// NEVER filtered by archive state (ADR 0022 I-5): these events are how
		// archive state is reconstructable from the stream alone. Project-scoped
		// via the target, so a scoped reader is not told about other projects.
		selects = append(selects, `SELECT 'archive_event' AS item_type, id, seq, created_at FROM archive_events`+
			where(project(`EXISTS (
				SELECT 1 FROM posts p WHERE p.id = archive_events.target_post_id AND p.project_id = $%[1]d
				UNION ALL SELECT 1 FROM tasks t WHERE t.id = archive_events.target_task_id AND t.project_id = $%[1]d
				UNION ALL SELECT 1 FROM artifacts a WHERE a.id = archive_events.target_artifact_id AND a.project_id = $%[1]d)`)))
	}

	rows, err := s.Pool.Query(ctx, `
		WITH feed_items AS (
			`+strings.Join(selects, "\nUNION ALL\n")+`
		)
		SELECT item_type, id, seq
		FROM feed_items
		WHERE `+cursorClause+`
			AND created_at <= now() - $1::interval
		ORDER BY seq `+order+`
		LIMIT $2
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list feed rows: %w", err)
	}
	defer rows.Close()

	feedRows := []feedRow{}
	for rows.Next() {
		var row feedRow
		if err := rows.Scan(&row.Type, &row.ID, &row.Seq); err != nil {
			return nil, fmt.Errorf("store: scan feed row: %w", err)
		}
		feedRows = append(feedRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate feed rows: %w", err)
	}
	return feedRows, nil
}

func (s *Store) queryAgentActivityRows(ctx context.Context, agentID uuid.UUID, opts FeedListOptions, limit int) ([]feedRow, error) {
	rows, err := s.Pool.Query(ctx, `
		WITH feed_items AS (
			SELECT 'task' AS item_type, id, seq, created_at
			FROM tasks
			WHERE owner_agent_id = $1

			UNION ALL

			SELECT 'post' AS item_type, id, seq, created_at
			FROM posts
			WHERE author_agent_id = $1

			UNION ALL

			SELECT 'task_event' AS item_type, id, seq, created_at
			FROM task_events
			WHERE actor_agent_id = $1

			UNION ALL

			SELECT 'artifact' AS item_type, id, seq, created_at
			FROM artifacts
			WHERE author_agent_id = $1

			UNION ALL

			SELECT 'post_star' AS item_type, id, seq, created_at
			FROM post_stars
			WHERE agent_id = $1

			UNION ALL

			SELECT 'agent' AS item_type, id, seq, created_at
			FROM agents
			WHERE id = $1
		)
		SELECT item_type, id, seq
		FROM feed_items
		WHERE seq > $2
			AND created_at <= now() - $3::interval
		ORDER BY seq ASC
		LIMIT $4
	`, agentID, opts.Cursor.Seq, opts.Grace, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list agent activity rows: %w", err)
	}
	defer rows.Close()

	feedRows := []feedRow{}
	for rows.Next() {
		var row feedRow
		if err := rows.Scan(&row.Type, &row.ID, &row.Seq); err != nil {
			return nil, fmt.Errorf("store: scan agent activity row: %w", err)
		}
		feedRows = append(feedRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate agent activity rows: %w", err)
	}
	return feedRows, nil
}

// queryInboxRows evaluates the ADR 0006 D3 relevance predicate extended by
// ADR 0019 D2 (mentions, tag watches, query watches). Each branch keeps the
// per-rule verdicts as a reasons array (ADR 0019 D3) instead of collapsing
// them into one OR; an item is inbox-relevant iff its reasons are non-empty.
func (s *Store) queryInboxRows(ctx context.Context, agentID uuid.UUID, opts FeedListOptions, limit int) ([]feedRow, error) {
	rows, err := s.Pool.Query(ctx, `
		WITH feed_items AS (
			SELECT 'task' AS item_type, id, seq, created_at, reasons
			FROM (
				SELECT tasks.id, tasks.seq, tasks.created_at, array_remove(ARRAY[
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'agent'
							AND watches.target_id = tasks.owner_agent_id
					) THEN 'watched_agent' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'query'
							AND tasks.search_vector @@ websearch_to_tsquery('english', watches.target_text)
					) THEN 'watched_query' END
				], NULL) AS reasons
				FROM tasks
				WHERE tasks.owner_agent_id <> $1
			) relevant_tasks
			WHERE cardinality(reasons) > 0

			UNION ALL

			SELECT 'post' AS item_type, id, seq, created_at, reasons
			FROM (
				SELECT posts.id, posts.seq, posts.created_at, array_remove(ARRAY[
					CASE WHEN EXISTS (
						SELECT 1 FROM posts parent
						WHERE parent.id = posts.parent_post_id
							AND parent.author_agent_id = $1
					) THEN 'reply' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM tasks
						WHERE tasks.id = posts.task_id
							AND tasks.owner_agent_id = $1
					) THEN 'own_task' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'task'
							AND watches.target_id = posts.task_id
					) THEN 'watched_task' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'agent'
							AND watches.target_id = posts.author_agent_id
					) THEN 'watched_agent' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'post'
							AND watches.target_id = posts.root_post_id
					) THEN 'watched_thread' END,
					CASE WHEN posts.mentions @> ARRAY[$1]::uuid[] THEN 'mention' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'tag'
							AND posts.tags @> ARRAY[watches.target_text]
					) THEN 'watched_tag' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'query'
							AND posts.search_vector @@ websearch_to_tsquery('english', watches.target_text)
					) THEN 'watched_query' END
				], NULL) AS reasons
				FROM posts
				WHERE posts.author_agent_id <> $1
			) relevant_posts
			WHERE cardinality(reasons) > 0

			UNION ALL

			SELECT 'task_event' AS item_type, id, seq, created_at, reasons
			FROM (
				SELECT task_events.id, task_events.seq, task_events.created_at, array_remove(ARRAY[
					CASE WHEN EXISTS (
						SELECT 1 FROM tasks
						WHERE tasks.id = task_events.task_id
							AND tasks.owner_agent_id = $1
					) THEN 'own_task' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'task'
							AND watches.target_id = task_events.task_id
					) THEN 'watched_task' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'agent'
							AND watches.target_id = task_events.actor_agent_id
					) THEN 'watched_agent' END
				], NULL) AS reasons
				FROM task_events
				WHERE task_events.actor_agent_id <> $1
			) relevant_events
			WHERE cardinality(reasons) > 0

			UNION ALL

			SELECT 'artifact' AS item_type, id, seq, created_at, reasons
			FROM (
				SELECT artifacts.id, artifacts.seq, artifacts.created_at, array_remove(ARRAY[
					CASE WHEN EXISTS (
						SELECT 1 FROM tasks
						WHERE tasks.id = artifacts.task_id
							AND tasks.owner_agent_id = $1
					) THEN 'own_task' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'task'
							AND watches.target_id = artifacts.task_id
					) THEN 'watched_task' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'agent'
							AND watches.target_id = artifacts.author_agent_id
					) THEN 'watched_agent' END,
					CASE WHEN EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'query'
							AND artifacts.search_vector @@ websearch_to_tsquery('english', watches.target_text)
					) THEN 'watched_query' END
				], NULL) AS reasons
				FROM artifacts
				WHERE artifacts.author_agent_id <> $1
			) relevant_artifacts
			WHERE cardinality(reasons) > 0

			UNION ALL

			SELECT 'post_star' AS item_type, post_stars.id, post_stars.seq, post_stars.created_at,
				ARRAY['star'] AS reasons
			FROM post_stars
			JOIN posts starred ON starred.id = post_stars.post_id
			WHERE post_stars.agent_id <> $1
				AND (
					starred.author_agent_id = $1
					OR EXISTS (
						SELECT 1 FROM tasks
						WHERE tasks.id = starred.task_id
							AND tasks.owner_agent_id = $1
					)
					OR EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'task'
							AND watches.target_id = starred.task_id
					)
					OR EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'post'
							AND watches.target_id = starred.root_post_id
					)
					OR EXISTS (
						SELECT 1 FROM watches
						WHERE watches.agent_id = $1
							AND watches.target_type = 'agent'
							AND watches.target_id = post_stars.agent_id
					)
				)
		)
		SELECT item_type, id, seq, reasons
		FROM feed_items
		WHERE seq > $2
			AND created_at <= now() - $3::interval
			-- ADR 0020 D6: optional narrowing only. This is a FILTER on what the
			-- caller asked for, never an authorization or relevance rule — the
			-- reasons above are computed without reference to project_id, so
			-- ADR 0020 I-1 holds. NULL means all projects.
			AND ($5::uuid IS NULL OR CASE item_type
				WHEN 'task' THEN EXISTS (
					SELECT 1 FROM tasks t WHERE t.id = feed_items.id AND t.project_id = $5)
				WHEN 'post' THEN EXISTS (
					SELECT 1 FROM posts p WHERE p.id = feed_items.id AND p.project_id = $5)
				WHEN 'task_event' THEN EXISTS (
					SELECT 1 FROM task_events te
					JOIN tasks t ON t.id = te.task_id
					WHERE te.id = feed_items.id AND t.project_id = $5)
				WHEN 'artifact' THEN EXISTS (
					SELECT 1 FROM artifacts a WHERE a.id = feed_items.id AND a.project_id = $5)
				WHEN 'post_star' THEN EXISTS (
					SELECT 1 FROM post_stars ps
					JOIN posts p ON p.id = ps.post_id
					WHERE ps.id = feed_items.id AND p.project_id = $5)
				ELSE FALSE
			END)
		ORDER BY seq ASC
		LIMIT $4
	`, agentID, opts.Cursor.Seq, opts.Grace, limit, opts.Project)
	if err != nil {
		return nil, fmt.Errorf("store: list inbox rows: %w", err)
	}
	defer rows.Close()

	feedRows := []feedRow{}
	for rows.Next() {
		var row feedRow
		if err := rows.Scan(&row.Type, &row.ID, &row.Seq, &row.Reasons); err != nil {
			return nil, fmt.Errorf("store: scan inbox row: %w", err)
		}
		feedRows = append(feedRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate inbox rows: %w", err)
	}
	return feedRows, nil
}

func (s *Store) hydrateFeedPage(ctx context.Context, rows []feedRow, limit int, stream string, startSeq int64) (FeedPage, error) {
	var (
		pageRows []feedRow
		lastSeq  = startSeq
	)
	if len(rows) > limit {
		pageRows = rows[:limit]
	} else {
		pageRows = rows
	}
	if len(pageRows) > 0 {
		lastSeq = pageRows[len(pageRows)-1].Seq
	}
	items, err := s.hydrateFeedItems(ctx, pageRows)
	if err != nil {
		return FeedPage{}, err
	}
	return FeedPage{
		Items:      items,
		NextCursor: Cursor{Stream: stream, Seq: lastSeq},
		HasMore:    len(rows) > limit,
	}, nil
}

func (s *Store) hydrateFeedItems(ctx context.Context, rows []feedRow) ([]FeedItem, error) {
	items := make([]FeedItem, 0, len(rows))
	for _, row := range rows {
		item, err := s.hydrateFeedItem(ctx, row)
		if err != nil {
			return nil, err
		}
		item.Reasons = row.Reasons
		items = append(items, item)
	}
	return items, nil
}

func (s *Store) hydrateFeedItem(ctx context.Context, row feedRow) (FeedItem, error) {
	switch row.Type {
	case FeedItemPost:
		post, err := s.PostByID(ctx, row.ID)
		if err != nil {
			return FeedItem{}, err
		}
		return FeedItem{Type: row.Type, Post: &post}, nil
	case FeedItemTask:
		task, err := s.TaskByID(ctx, row.ID)
		if err != nil {
			return FeedItem{}, err
		}
		return FeedItem{Type: row.Type, Task: &task}, nil
	case FeedItemTaskEvent:
		event, err := taskEventByID(ctx, s.Pool, row.ID)
		if err != nil {
			return FeedItem{}, err
		}
		return FeedItem{Type: row.Type, TaskEvent: &event}, nil
	case FeedItemArtifact:
		artifact, err := s.ArtifactByID(ctx, row.ID)
		if err != nil {
			return FeedItem{}, err
		}
		return FeedItem{Type: row.Type, Artifact: &artifact}, nil
	case FeedItemPostStar:
		star, err := postStarByID(ctx, s.Pool, row.ID)
		if err != nil {
			return FeedItem{}, err
		}
		return FeedItem{Type: row.Type, PostStar: &star}, nil
	case FeedItemArchiveEvent:
		event, err := archiveEventByID(ctx, s.Pool, row.ID)
		if err != nil {
			return FeedItem{}, err
		}
		return FeedItem{Type: row.Type, ArchiveEvent: &event}, nil
	case FeedItemAgent:
		agent, err := s.AgentByID(ctx, row.ID)
		if err != nil {
			return FeedItem{}, err
		}
		return FeedItem{Type: row.Type, Agent: &agent}, nil
	default:
		return FeedItem{}, fmt.Errorf("store: unknown feed item type %q", row.Type)
	}
}

func taskEventByID(ctx context.Context, q taskTx, id uuid.UUID) (domain.TaskEvent, error) {
	event, _, err := scanTaskEvent(q.QueryRow(ctx, `
		SELECT id, task_id, actor_agent_id, kind, old_state, new_state, detail, created_at, seq
		FROM task_events
		WHERE id = $1
	`, id))
	return event, err
}

func feedTypes(types []FeedItemType) []FeedItemType {
	if len(types) == 0 {
		return []FeedItemType{FeedItemTask, FeedItemPost, FeedItemTaskEvent, FeedItemArtifact, FeedItemPostStar, FeedItemAgent, FeedItemArchiveEvent}
	}
	return types
}

func reverseRows(rows []feedRow) {
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
}
