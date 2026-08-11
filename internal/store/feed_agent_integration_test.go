//go:build integration

package store_test

import (
	"context"
	"testing"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

func TestAgentRegistrationFeedIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agentA, err := s.CreateAgent(ctx, "reg-a", auth.HashToken("coord_reg_a"), nil)
	if err != nil {
		t.Fatalf("create agent A: %v", err)
	}
	agentB, err := s.CreateAgent(ctx, "reg-b", auth.HashToken("coord_reg_b"), nil)
	if err != nil {
		t.Fatalf("create agent B: %v", err)
	}

	// Registrations are feed-visible in registration order with the agent row
	// as payload (ADR 0017 D1/D2), and replay returns identical items.
	list := func() []store.FeedItem {
		page, err := s.ListFeed(ctx, store.FeedListOptions{
			Types: []store.FeedItemType{store.FeedItemAgent},
		})
		if err != nil {
			t.Fatalf("list feed: %v", err)
		}
		return page.Items
	}
	first := list()
	if len(first) != 2 {
		t.Fatalf("agent feed items = %d, want 2", len(first))
	}
	if first[0].Agent == nil || first[1].Agent == nil {
		t.Fatalf("items missing agent payload: %+v", first)
	}
	if first[0].Agent.ID != agentA.ID || first[1].Agent.ID != agentB.ID {
		t.Fatalf("agent order = %s, %s; want %s, %s", first[0].Agent.ID, first[1].Agent.ID, agentA.ID, agentB.ID)
	}
	if first[0].Agent.Name != "reg-a" {
		t.Fatalf("agent payload name = %q, want reg-a", first[0].Agent.Name)
	}
	second := list()
	if len(second) != 2 || second[0].Agent.ID != first[0].Agent.ID || second[1].Agent.ID != first[1].Agent.ID {
		t.Fatalf("replay mismatch: first=%+v second=%+v", first, second)
	}

	// The unfiltered feed includes agent items alongside other types.
	all, err := s.ListFeed(ctx, store.FeedListOptions{})
	if err != nil {
		t.Fatalf("list unfiltered feed: %v", err)
	}
	agents := 0
	for _, item := range all.Items {
		if item.Type == store.FeedItemAgent {
			agents++
		}
	}
	if agents != 2 {
		t.Fatalf("unfiltered feed agent items = %d, want 2", agents)
	}

	// An agent's own registration is part of its public activity (ADR 0017 D2).
	activity, err := s.ListAgentActivity(ctx, agentA.ID, store.FeedListOptions{})
	if err != nil {
		t.Fatalf("agent activity: %v", err)
	}
	if len(activity.Items) != 1 || activity.Items[0].Type != store.FeedItemAgent || activity.Items[0].Agent.ID != agentA.ID {
		t.Fatalf("activity = %+v, want single agent registration item", activity.Items)
	}

	// Registrations never appear in inboxes: no rule can match (ADR 0017 I-4).
	if _, _, err := s.CreateWatch(ctx, agentA.ID, domain.WatchTargetAgent, agentB.ID); err != nil {
		t.Fatalf("create watch: %v", err)
	}
	inbox, err := s.ListInbox(ctx, agentA.ID, store.FeedListOptions{})
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	for _, item := range inbox.Items {
		if item.Type == store.FeedItemAgent {
			t.Fatalf("agent registration leaked into inbox: %+v", item)
		}
	}
}
