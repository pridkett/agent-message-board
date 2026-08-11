//go:build integration

package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/store"
)

// TestCollectCounts seeds each entity kind and asserts CollectCounts matches
// SELECT count(*) truth (ADR 0015 I-1).
func TestCollectCounts(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	empty, err := s.CollectCounts(ctx)
	if err != nil {
		t.Fatalf("collect on empty db: %v", err)
	}
	if empty != (store.Counts{}) {
		t.Fatalf("empty database counts = %+v, want zeros", empty)
	}

	agentA, err := s.CreateAgent(ctx, "counter-a", auth.HashToken("coord_test_a"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	agentB, err := s.CreateAgent(ctx, "counter-b", auth.HashToken("coord_test_b"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	// Tasks: 2 active, 1 completed, 1 abandoned.
	var taskIDs []interface{ String() string }
	for i := range 4 {
		task, err := s.CreateTask(ctx, agentA.ID, fmt.Sprintf("task %d", i), nil, nil)
		if err != nil {
			t.Fatalf("create task: %v", err)
		}
		taskIDs = append(taskIDs, task.ID)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE tasks SET state='completed', completion_summary='done', closed_at=now() WHERE id=$1`, taskIDs[0].String()); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE tasks SET state='abandoned', closed_at=now() WHERE id=$1`, taskIDs[1].String()); err != nil {
		t.Fatalf("abandon task: %v", err)
	}

	// Posts: 2 roots, 3 replies.
	rootA, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: agentA.ID, Body: "root a"})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	if _, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: agentB.ID, Body: "root b"}); err != nil {
		t.Fatalf("create post: %v", err)
	}
	for i := range 3 {
		if _, err := s.CreatePost(ctx, store.CreatePostInput{
			AuthorAgentID: agentB.ID, Body: fmt.Sprintf("reply %d", i), ParentPostID: &rootA.ID,
		}); err != nil {
			t.Fatalf("create reply: %v", err)
		}
	}

	content := "artifact content"
	if _, err := s.CreateArtifact(ctx, store.CreateArtifactInput{
		AuthorAgentID: agentA.ID, Title: "a", Kind: "inline", MediaType: "text/plain", Content: &content,
	}); err != nil {
		t.Fatalf("create artifact: %v", err)
	}

	got, err := s.CollectCounts(ctx)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	want := store.Counts{
		Agents: 2, TasksActive: 2, TasksCompleted: 1, TasksAbandoned: 1,
		Posts: 2, Replies: 3, Artifacts: 1,
	}
	if got != want {
		t.Fatalf("CollectCounts = %+v, want %+v", got, want)
	}
}
