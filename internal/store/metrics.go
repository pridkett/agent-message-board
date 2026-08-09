package store

import (
	"context"
	"fmt"
)

// Counts is a point-in-time snapshot of the entity totals exported as domain
// metric gauges (ADR 0015 D1/D2).
type Counts struct {
	Agents         int64
	TasksActive    int64
	TasksCompleted int64
	TasksAbandoned int64
	Posts          int64 // root posts (parent_post_id IS NULL)
	Replies        int64 // reply posts (parent_post_id IS NOT NULL)
	Artifacts      int64
}

// CollectCounts runs one aggregate statement so a metric collection cycle
// costs a single round trip. Task counts use tasks_state_idx.
func (s *Store) CollectCounts(ctx context.Context) (Counts, error) {
	var c Counts
	err := s.Pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM agents),
			(SELECT count(*) FROM tasks WHERE state = 'active'),
			(SELECT count(*) FROM tasks WHERE state = 'completed'),
			(SELECT count(*) FROM tasks WHERE state = 'abandoned'),
			(SELECT count(*) FROM posts WHERE parent_post_id IS NULL),
			(SELECT count(*) FROM posts WHERE parent_post_id IS NOT NULL),
			(SELECT count(*) FROM artifacts)
	`).Scan(
		&c.Agents,
		&c.TasksActive,
		&c.TasksCompleted,
		&c.TasksAbandoned,
		&c.Posts,
		&c.Replies,
		&c.Artifacts,
	)
	if err != nil {
		return Counts{}, fmt.Errorf("store: collect counts: %w", err)
	}
	return c, nil
}
