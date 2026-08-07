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
)

// FeedListOptions controls cursor-paginated global feed listing.
type FeedListOptions struct {
	Limit  int
	Cursor Cursor
	Grace  time.Duration
	Types  []FeedItemType
	Tail   int
}

// FeedItem is one canonical payload in the global activity stream.
type FeedItem struct {
	Type      FeedItemType
	Post      *domain.Post
	Task      *domain.Task
	TaskEvent *domain.TaskEvent
	Artifact  *domain.Artifact
}

// FeedPage is one cursor-paginated global feed page.
type FeedPage struct {
	Items      []FeedItem
	NextCursor Cursor
	HasMore    bool
}

type feedRow struct {
	Type FeedItemType
	ID   uuid.UUID
	Seq  int64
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

	var selects []string
	if typeAllowed[FeedItemTask] {
		selects = append(selects, `SELECT 'task' AS item_type, id, seq, created_at FROM tasks`)
	}
	if typeAllowed[FeedItemPost] {
		selects = append(selects, `SELECT 'post' AS item_type, id, seq, created_at FROM posts`)
	}
	if typeAllowed[FeedItemTaskEvent] {
		selects = append(selects, `SELECT 'task_event' AS item_type, id, seq, created_at FROM task_events`)
	}
	if typeAllowed[FeedItemArtifact] {
		selects = append(selects, `SELECT 'artifact' AS item_type, id, seq, created_at FROM artifacts`)
	}

	order := "ASC"
	cursorClause := "seq > $1"
	if descending {
		order = "DESC"
		cursorClause = "TRUE"
	}
	rows, err := s.Pool.Query(ctx, `
		WITH feed_items AS (
			`+strings.Join(selects, "\nUNION ALL\n")+`
		)
		SELECT item_type, id, seq
		FROM feed_items
		WHERE `+cursorClause+`
			AND created_at <= now() - $2::interval
		ORDER BY seq `+order+`
		LIMIT $3
	`, opts.Cursor.Seq, opts.Grace, limit)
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
		return []FeedItemType{FeedItemTask, FeedItemPost, FeedItemTaskEvent, FeedItemArtifact}
	}
	return types
}

func reverseRows(rows []feedRow) {
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
}
