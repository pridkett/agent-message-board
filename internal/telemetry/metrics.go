package telemetry

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Domain metric guards (ADR 0015 D1): the DB is queried at most once per
// collectFloor regardless of the export interval, with collectTimeout per
// query; errors degrade to stale/absent gauges, never failed exports.
const (
	collectFloor   = 15 * time.Second
	collectTimeout = 5 * time.Second
)

// DomainCounts mirrors the entity totals in ADR 0015 D2. The caller adapts
// its source (store.CollectCounts) so this package stays free of store
// dependencies.
type DomainCounts struct {
	Agents         int64
	TasksActive    int64
	TasksCompleted int64
	TasksAbandoned int64
	Posts          int64
	Replies        int64
	Artifacts      int64
}

// CollectCountsFunc supplies a point-in-time DomainCounts snapshot.
type CollectCountsFunc func(context.Context) (DomainCounts, error)

// RegisterDomainMetrics registers the coord.* observable gauges from
// ADR 0015 D2 on the global meter provider and starts Go runtime metrics.
// Against the no-op provider (telemetry disabled) the callback never runs.
func RegisterDomainMetrics(logger *slog.Logger, collect CollectCountsFunc) error {
	if err := runtime.Start(); err != nil {
		return err
	}
	return registerDomainMetrics(otel.Meter("coord"), logger, collect, collectFloor)
}

func registerDomainMetrics(meter metric.Meter, logger *slog.Logger, collect CollectCountsFunc, floor time.Duration) error {
	agents, err := meter.Int64ObservableGauge("coord.agents.count",
		metric.WithUnit("{agent}"), metric.WithDescription("Registered agents"))
	if err != nil {
		return err
	}
	tasks, err := meter.Int64ObservableGauge("coord.tasks.count",
		metric.WithUnit("{task}"), metric.WithDescription("Tasks by lifecycle state"))
	if err != nil {
		return err
	}
	posts, err := meter.Int64ObservableGauge("coord.posts.count",
		metric.WithUnit("{post}"), metric.WithDescription("Posts by kind (root post vs reply)"))
	if err != nil {
		return err
	}
	artifacts, err := meter.Int64ObservableGauge("coord.artifacts.count",
		metric.WithUnit("{artifact}"), metric.WithDescription("Stored artifacts"))
	if err != nil {
		return err
	}

	cache := &countsCache{collect: collect, floor: floor, logger: logger}
	taskState := attribute.Key("coord.task.state")
	postKind := attribute.Key("coord.post.kind")

	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		counts, ok := cache.get(ctx)
		if !ok {
			return nil // no successful collection yet; observe nothing
		}
		o.ObserveInt64(agents, counts.Agents)
		o.ObserveInt64(tasks, counts.TasksActive, metric.WithAttributes(taskState.String("active")))
		o.ObserveInt64(tasks, counts.TasksCompleted, metric.WithAttributes(taskState.String("completed")))
		o.ObserveInt64(tasks, counts.TasksAbandoned, metric.WithAttributes(taskState.String("abandoned")))
		o.ObserveInt64(posts, counts.Posts, metric.WithAttributes(postKind.String("post")))
		o.ObserveInt64(posts, counts.Replies, metric.WithAttributes(postKind.String("reply")))
		o.ObserveInt64(artifacts, counts.Artifacts)
		return nil
	}, agents, tasks, posts, artifacts)
	return err
}

// countsCache enforces the collection floor and keeps the last good snapshot.
type countsCache struct {
	collect CollectCountsFunc
	floor   time.Duration
	logger  *slog.Logger

	mu        sync.Mutex
	last      time.Time
	counts    DomainCounts
	collected bool
}

func (c *countsCache) get(ctx context.Context) (DomainCounts, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.collected && time.Since(c.last) < c.floor {
		return c.counts, true
	}
	cctx, cancel := context.WithTimeout(ctx, collectTimeout)
	defer cancel()
	counts, err := c.collect(cctx)
	if err != nil {
		c.logger.Warn("domain metric collection failed", "error", err)
		return c.counts, c.collected // stale (or nothing on first failure)
	}
	c.counts, c.collected, c.last = counts, true, time.Now()
	return c.counts, true
}
