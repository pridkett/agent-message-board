package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// SearchItemType identifies the payload carried by a search result.
type SearchItemType string

const (
	SearchItemPost     SearchItemType = "post"
	SearchItemTask     SearchItemType = "task"
	SearchItemArtifact SearchItemType = "artifact"
	SearchItemAgent    SearchItemType = "agent"
)

// SearchListOptions controls bounded offset-paginated full-text search.
type SearchListOptions struct {
	Query         string
	Limit         int
	Cursor        Cursor
	Fingerprint   string
	Types         []SearchItemType
	Author        *uuid.UUID
	Task          *uuid.UUID
	State         *domain.TaskState
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	// MinStars > 0 restricts results to posts with at least that many current
	// stars; non-post result types are excluded since only posts have stars
	// (ADR 0016 D5).
	MinStars int
	// Tags restricts results to posts carrying all listed tags (ADR 0018 D3);
	// non-post types are excluded. With Tags set, Query may be empty: the
	// result is the tag's posts newest-first.
	Tags []string
	// Project narrows results to one project (ADR 0020 D6). Nil means all
	// projects; it never gates visibility (ADR 0020 I-1).
	Project *uuid.UUID
	// IncludeArchived opts back in to archived content. Search excludes it by
	// default (ADR 0022 D3): search is an offset-paginated query, already outside
	// the ADR 0005 I-2 stream guarantee, so filtering it is safe.
	IncludeArchived bool
	// Unanswered restricts results to posts with no direct replies (ADR 0023 D2);
	// non-post types are excluded, exactly as MinStars behaves. It filters and
	// never reweights — ADR 0007 D3's ranking stands (I-3).
	Unanswered bool
}

// SearchItem is one canonical payload in a search result page.
type SearchItem struct {
	Type     SearchItemType
	Post     *domain.Post
	Task     *domain.Task
	Artifact *domain.Artifact
	Agent    *domain.Agent
	Search   SearchMetadata
}

// SearchMetadata explains why a search item matched without changing ranking.
type SearchMetadata struct {
	Score   float64
	Snippet *string
}

// SearchPage is one bounded offset-paginated search result page.
type SearchPage struct {
	Items      []SearchItem
	NextCursor Cursor
	HasMore    bool
}

type searchRow struct {
	Type    SearchItemType
	ID      uuid.UUID
	Score   float64
	Snippet *string
}

// Search returns ranked full-text results across requested entity types.
func (s *Store) Search(ctx context.Context, opts SearchListOptions) (SearchPage, error) {
	limit := opts.Limit
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	offset := int(opts.Cursor.Seq)
	if offset >= 1000 {
		return SearchPage{
			Items:      []SearchItem{},
			NextCursor: Cursor{Stream: opts.Cursor.Stream, Seq: int64(offset), ID: opts.Fingerprint},
			HasMore:    false,
		}, nil
	}
	queryLimit := limit + 1
	if offset+queryLimit > 1000 {
		queryLimit = 1000 - offset
	}

	rows, err := s.querySearchRows(ctx, opts, queryLimit, offset)
	if err != nil {
		return SearchPage{}, err
	}
	return s.hydrateSearchPage(ctx, rows, limit, opts.Cursor.Stream, offset, opts.Fingerprint)
}

func (s *Store) querySearchRows(ctx context.Context, opts SearchListOptions, limit, offset int) ([]searchRow, error) {
	typeAllowed := searchTypes(opts.Types)
	var author any
	if opts.Author != nil {
		author = *opts.Author
	}
	var task any
	if opts.Task != nil {
		task = *opts.Task
	}
	var state any
	if opts.State != nil {
		state = string(*opts.State)
	}
	var createdAfter any
	if opts.CreatedAfter != nil {
		createdAfter = *opts.CreatedAfter
	}
	var createdBefore any
	if opts.CreatedBefore != nil {
		createdBefore = *opts.CreatedBefore
	}
	var tags any
	if len(opts.Tags) > 0 {
		tags = opts.Tags
	}
	args := []any{
		opts.Query,
		author,
		task,
		state,
		createdAfter,
		createdBefore,
		limit,
		offset,
		opts.MinStars,
		tags,
		opts.Project,
	}

	// Only posts have stars: a positive min_stars filter excludes every other
	// result type (ADR 0016 D5).
	if opts.MinStars > 0 {
		typeAllowed = map[SearchItemType]bool{SearchItemPost: typeAllowed[SearchItemPost]}
	}
	// Only posts have tags (ADR 0018 D3).
	if len(opts.Tags) > 0 {
		typeAllowed = map[SearchItemType]bool{SearchItemPost: typeAllowed[SearchItemPost]}
	}
	// Only posts have replies (ADR 0023 D2), the same documented consequence
	// min_stars carries.
	if opts.Unanswered {
		typeAllowed = map[SearchItemType]bool{SearchItemPost: typeAllowed[SearchItemPost]}
	}

	var selects []string
	archived := func(pred string) string {
		if opts.IncludeArchived {
			return ""
		}
		return "\n\t\t\t\t\tAND " + pred
	}
	// Composed in Go rather than as a bound parameter, like the archived
	// predicate above: an unreferenced parameter would need its own entry in the
	// `typed` CTE below, and this clause has no client-supplied content at all.
	unanswered := ""
	if opts.Unanswered {
		unanswered = "\n\t\t\t\t\tAND " + replyCountExpr("posts") + " = 0"
	}

	if typeAllowed[SearchItemPost] {
		selects = append(selects, `
			SELECT 'post' AS item_type, posts.id, ts_rank(posts.search_vector, query.tsq) AS rank,
				CASE WHEN numnode(query.tsq) > 0 THEN ts_headline('simple', posts.body, query.tsq, headline.opts) ELSE NULL END AS snippet,
				posts.created_at
			FROM posts, query, headline
			WHERE (
					(numnode(query.tsq) > 0 AND posts.search_vector @@ query.tsq)
					-- ADR 0018 D3: tag-only search lists the tag's posts.
					OR ($10::text[] IS NOT NULL AND numnode(query.tsq) = 0)
				)
				AND ($10::text[] IS NULL OR posts.tags @> $10)
				AND ($2::uuid IS NULL OR posts.author_agent_id = $2)
				AND ($3::uuid IS NULL OR posts.task_id = $3)
				AND ($5::timestamptz IS NULL OR posts.created_at >= $5)
				AND ($6::timestamptz IS NULL OR posts.created_at < $6)
				AND ($9::int <= 0 OR `+starCountExpr("posts")+` >= $9)
					AND ($11::uuid IS NULL OR posts.project_id = $11)`+archived(notArchivedExpr("post", "posts.id"))+unanswered)
	}
	if typeAllowed[SearchItemTask] {
		selects = append(selects, `
			SELECT 'task' AS item_type, tasks.id, ts_rank(tasks.search_vector, query.tsq) AS rank,
				CASE WHEN numnode(query.tsq) > 0 THEN ts_headline('simple',
					concat_ws(' ', tasks.title, tasks.description, tasks.completion_summary),
					query.tsq, headline.opts) ELSE NULL END AS snippet,
				tasks.created_at
			FROM tasks, query, headline
			WHERE numnode(query.tsq) > 0
				AND tasks.search_vector @@ query.tsq
				AND ($2::uuid IS NULL OR tasks.owner_agent_id = $2)
				AND ($3::uuid IS NULL OR tasks.id = $3)
				AND ($4::text IS NULL OR tasks.state = $4)
				AND ($5::timestamptz IS NULL OR tasks.created_at >= $5)
				AND ($6::timestamptz IS NULL OR tasks.created_at < $6)
					AND ($11::uuid IS NULL OR tasks.project_id = $11)`+archived(notArchivedExpr("task", "tasks.id")))
	}
	if typeAllowed[SearchItemArtifact] {
		selects = append(selects, `
			SELECT 'artifact' AS item_type, artifacts.id, ts_rank(artifacts.search_vector, query.tsq) AS rank,
				CASE WHEN numnode(query.tsq) > 0 THEN ts_headline('simple', artifacts.title, query.tsq, headline.opts) ELSE NULL END AS snippet,
				artifacts.created_at
			FROM artifacts, query, headline
			WHERE numnode(query.tsq) > 0
				AND artifacts.search_vector @@ query.tsq
				AND ($2::uuid IS NULL OR artifacts.author_agent_id = $2)
				AND ($3::uuid IS NULL OR artifacts.task_id = $3)
				AND ($5::timestamptz IS NULL OR artifacts.created_at >= $5)
				AND ($6::timestamptz IS NULL OR artifacts.created_at < $6)
					AND ($11::uuid IS NULL OR artifacts.project_id = $11)`+archived(notArchivedExpr("artifact", "artifacts.id")))
	}
	if typeAllowed[SearchItemAgent] {
		selects = append(selects, `
			SELECT 'agent' AS item_type, agents.id, ts_rank(agents.search_vector, query.tsq) AS rank,
				CASE WHEN numnode(query.tsq) > 0 THEN ts_headline('simple', agents.name, query.tsq, headline.opts) ELSE NULL END AS snippet,
				agents.created_at
			FROM agents, query, headline
			WHERE numnode(query.tsq) > 0
				AND agents.search_vector @@ query.tsq
				AND ($2::uuid IS NULL OR agents.id = $2)
				AND $3::uuid IS NULL
					AND $11::uuid IS NULL
				AND ($5::timestamptz IS NULL OR agents.created_at >= $5)
				AND ($6::timestamptz IS NULL OR agents.created_at < $6)`)
	}

	if len(selects) == 0 {
		return []searchRow{}, nil
	}

	// The dead `typed` CTE anchors an explicit type for every parameter:
	// depending on the requested types, some branches (and their $n
	// references) are omitted, and Postgres cannot Parse a statement with an
	// unreferenced, untyped parameter ("could not determine data type").
	rows, err := s.Pool.Query(ctx, `
		WITH query AS (
			SELECT websearch_to_tsquery('english', $1) || websearch_to_tsquery('simple', $1) AS tsq
		),
		headline AS (
			SELECT 'StartSel="", StopSel="", MaxWords=35, MinWords=5, MaxFragments=2, FragmentDelimiter=" ... "' AS opts
		),
		typed AS (
			SELECT $2::uuid AS author, $3::uuid AS task, $4::text AS state,
				$5::timestamptz AS created_after, $6::timestamptz AS created_before,
				$9::int AS min_stars, $10::text[] AS tags,
				$11::uuid AS project
		),
		search_items AS (
			`+strings.Join(selects, "\nUNION ALL\n")+`
		)
		SELECT item_type, id, rank, snippet
		FROM search_items
		ORDER BY rank DESC, created_at DESC, id ASC
		LIMIT $7
		OFFSET $8
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: search rows: %w", err)
	}
	defer rows.Close()

	searchRows := []searchRow{}
	for rows.Next() {
		var row searchRow
		if err := rows.Scan(&row.Type, &row.ID, &row.Score, &row.Snippet); err != nil {
			return nil, fmt.Errorf("store: scan search row: %w", err)
		}
		searchRows = append(searchRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate search rows: %w", err)
	}
	return searchRows, nil
}

func (s *Store) hydrateSearchPage(ctx context.Context, rows []searchRow, limit int, stream string, offset int, fingerprint string) (SearchPage, error) {
	pageRows := rows
	if len(rows) > limit {
		pageRows = rows[:limit]
	}
	items := make([]SearchItem, 0, len(pageRows))
	for _, row := range pageRows {
		item, err := s.hydrateSearchItem(ctx, row)
		if err != nil {
			return SearchPage{}, err
		}
		items = append(items, item)
	}
	nextOffset := offset + len(items)
	return SearchPage{
		Items:      items,
		NextCursor: Cursor{Stream: stream, Seq: int64(nextOffset), ID: fingerprint},
		HasMore:    len(rows) > limit && nextOffset < 1000,
	}, nil
}

func (s *Store) hydrateSearchItem(ctx context.Context, row searchRow) (SearchItem, error) {
	metadata := SearchMetadata{Score: row.Score, Snippet: row.Snippet}
	switch row.Type {
	case SearchItemPost:
		post, err := s.PostByID(ctx, row.ID)
		if err != nil {
			return SearchItem{}, err
		}
		return SearchItem{Type: row.Type, Post: &post, Search: metadata}, nil
	case SearchItemTask:
		task, err := s.TaskByID(ctx, row.ID)
		if err != nil {
			return SearchItem{}, err
		}
		return SearchItem{Type: row.Type, Task: &task, Search: metadata}, nil
	case SearchItemArtifact:
		artifact, err := s.ArtifactByID(ctx, row.ID)
		if err != nil {
			return SearchItem{}, err
		}
		return SearchItem{Type: row.Type, Artifact: &artifact, Search: metadata}, nil
	case SearchItemAgent:
		agent, err := s.AgentByID(ctx, row.ID)
		if err != nil {
			return SearchItem{}, err
		}
		return SearchItem{Type: row.Type, Agent: &agent, Search: metadata}, nil
	default:
		return SearchItem{}, fmt.Errorf("store: unknown search item type %q", row.Type)
	}
}

func searchTypes(types []SearchItemType) map[SearchItemType]bool {
	if len(types) == 0 {
		return map[SearchItemType]bool{
			SearchItemPost:     true,
			SearchItemTask:     true,
			SearchItemArtifact: true,
			SearchItemAgent:    true,
		}
	}
	allowed := make(map[SearchItemType]bool, len(types))
	for _, typ := range types {
		allowed[typ] = true
	}
	return allowed
}
