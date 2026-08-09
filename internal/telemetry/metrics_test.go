package telemetry

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func collectOnce(t *testing.T, reader *sdkmetric.ManualReader) metricdata.ResourceMetrics {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}
	return rm
}

func gaugePoints(t *testing.T, rm metricdata.ResourceMetrics, name string) []metricdata.DataPoint[int64] {
	t.Helper()
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				g, ok := m.Data.(metricdata.Gauge[int64])
				if !ok {
					t.Fatalf("%s is %T, want int64 gauge", name, m.Data)
				}
				return g.DataPoints
			}
		}
	}
	return nil
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
}

func TestDomainGaugesObserveCounts(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")

	counts := DomainCounts{
		Agents: 3, TasksActive: 2, TasksCompleted: 5, TasksAbandoned: 1,
		Posts: 7, Replies: 11, Artifacts: 4,
	}
	err := registerDomainMetrics(meter, testLogger(), func(context.Context) (DomainCounts, error) {
		return counts, nil
	}, 0)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	rm := collectOnce(t, reader)
	if pts := gaugePoints(t, rm, "coord.agents.count"); len(pts) != 1 || pts[0].Value != 3 {
		t.Fatalf("coord.agents.count = %+v, want single point 3", pts)
	}
	taskPts := gaugePoints(t, rm, "coord.tasks.count")
	if len(taskPts) != 3 {
		t.Fatalf("coord.tasks.count has %d series, want 3 states", len(taskPts))
	}
	wantStates := map[string]int64{"active": 2, "completed": 5, "abandoned": 1}
	for _, pt := range taskPts {
		state, ok := pt.Attributes.Value(attribute.Key("coord.task.state"))
		if !ok {
			t.Fatalf("task point missing coord.task.state: %+v", pt)
		}
		if pt.Value != wantStates[state.AsString()] {
			t.Fatalf("coord.tasks.count{state=%s} = %d, want %d", state.AsString(), pt.Value, wantStates[state.AsString()])
		}
	}
	postPts := gaugePoints(t, rm, "coord.posts.count")
	wantKinds := map[string]int64{"post": 7, "reply": 11}
	for _, pt := range postPts {
		kind, _ := pt.Attributes.Value(attribute.Key("coord.post.kind"))
		if pt.Value != wantKinds[kind.AsString()] {
			t.Fatalf("coord.posts.count{kind=%s} = %d, want %d", kind.AsString(), pt.Value, wantKinds[kind.AsString()])
		}
	}
	if pts := gaugePoints(t, rm, "coord.artifacts.count"); len(pts) != 1 || pts[0].Value != 4 {
		t.Fatalf("coord.artifacts.count = %+v, want single point 4", pts)
	}
}

func TestDomainGaugesCollectionFloor(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")

	calls := 0
	err := registerDomainMetrics(meter, testLogger(), func(context.Context) (DomainCounts, error) {
		calls++
		return DomainCounts{Agents: int64(calls)}, nil
	}, time.Hour)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	collectOnce(t, reader)
	rm := collectOnce(t, reader)
	if calls != 1 {
		t.Fatalf("collect fn called %d times within floor, want 1 (ADR 0015 D1)", calls)
	}
	if pts := gaugePoints(t, rm, "coord.agents.count"); len(pts) != 1 || pts[0].Value != 1 {
		t.Fatalf("cached value not re-reported: %+v", pts)
	}
}

func TestDomainGaugesErrorSkipsObservation(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")

	fail := true
	err := registerDomainMetrics(meter, testLogger(), func(context.Context) (DomainCounts, error) {
		if fail {
			return DomainCounts{}, errors.New("db down")
		}
		return DomainCounts{Agents: 9}, nil
	}, 0)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	rm := collectOnce(t, reader)
	if pts := gaugePoints(t, rm, "coord.agents.count"); len(pts) != 0 {
		t.Fatalf("gauge observed despite collection failure: %+v (ADR 0015 I-3)", pts)
	}

	fail = false
	rm = collectOnce(t, reader)
	if pts := gaugePoints(t, rm, "coord.agents.count"); len(pts) != 1 || pts[0].Value != 9 {
		t.Fatalf("gauge not observed after recovery: %+v", pts)
	}

	fail = true
	rm = collectOnce(t, reader)
	if pts := gaugePoints(t, rm, "coord.agents.count"); len(pts) != 1 || pts[0].Value != 9 {
		t.Fatalf("stale value not kept across later failure: %+v", pts)
	}
}
