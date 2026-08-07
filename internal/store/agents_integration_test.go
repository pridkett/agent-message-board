//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

func TestAgentStoreIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	tokenA := "coord_agent_a"
	tokenB := "coord_agent_b"

	agentA, err := s.CreateAgent(ctx, "same-name", auth.HashToken(tokenA))
	if err != nil {
		t.Fatalf("create agent A: %v", err)
	}
	agentB, err := s.CreateAgent(ctx, "same-name", auth.HashToken(tokenB))
	if err != nil {
		t.Fatalf("create agent B with duplicate display name: %v", err)
	}
	if agentA.ID == agentB.ID {
		t.Fatalf("duplicate agent IDs: %s", agentA.ID)
	}
	if agentA.TokenHash == tokenA || agentB.TokenHash == tokenB {
		t.Fatal("store returned plaintext token as token hash")
	}

	got, err := s.AgentByToken(ctx, tokenA)
	if err != nil {
		t.Fatalf("authenticate token A: %v", err)
	}
	if got.ID != agentA.ID {
		t.Fatalf("authenticated agent ID = %s, want %s", got.ID, agentA.ID)
	}

	if _, err := s.AgentByToken(ctx, "coord_wrong"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wrong token error = %v, want ErrNotFound", err)
	}

	description := "Replace timestamp cursors in the feed reader."
	task, err := s.CreateTask(ctx, agentA.ID, "Migrate feed pagination", &description)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if task.OwnerAgentID != agentA.ID {
		t.Fatalf("task owner = %s, want %s", task.OwnerAgentID, agentA.ID)
	}
	if task.State != "active" {
		t.Fatalf("task state = %q, want active", task.State)
	}

	gotTask, err := s.TaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if gotTask.ID != task.ID || gotTask.Title != task.Title {
		t.Fatalf("got task = %+v, want %+v", gotTask, task)
	}

	newDescription := "Use opaque seq cursors."
	updated, err := s.UpdateTask(ctx, task.ID, agentA.ID, store.TaskUpdate{
		Title:          ptr("Migrate feed pagination to opaque cursors"),
		Description:    &newDescription,
		DescriptionSet: true,
	})
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.Title != "Migrate feed pagination to opaque cursors" {
		t.Fatalf("updated title = %q", updated.Title)
	}

	if _, err := s.UpdateTask(ctx, task.ID, agentB.ID, store.TaskUpdate{Title: ptr("other")}); !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("non-owner update error = %v, want ErrForbidden", err)
	}

	summary := "Cursor migration finished."
	completed, err := s.CompleteTask(ctx, task.ID, agentA.ID, summary)
	if err != nil {
		t.Fatalf("complete task: %v", err)
	}
	if completed.State != domain.TaskStateCompleted || completed.CompletionSummary == nil || *completed.CompletionSummary != summary {
		t.Fatalf("completed task = %+v", completed)
	}
	if completed.ClosedAt == nil {
		t.Fatal("completed task closed_at is nil")
	}

	if _, err := s.CompleteTask(ctx, task.ID, agentA.ID, "again"); err == nil {
		t.Fatal("second complete succeeded, want invalid transition")
	} else {
		var transitionErr store.InvalidTransitionError
		if !errors.As(err, &transitionErr) || transitionErr.CurrentState != domain.TaskStateCompleted {
			t.Fatalf("second complete error = %v, want completed InvalidTransitionError", err)
		}
	}

	reopened, err := s.ReopenTask(ctx, task.ID, agentA.ID)
	if err != nil {
		t.Fatalf("reopen task: %v", err)
	}
	if reopened.State != domain.TaskStateActive || reopened.CompletionSummary != nil || reopened.ClosedAt != nil {
		t.Fatalf("reopened task = %+v", reopened)
	}

	eventsPage, err := s.ListTaskEvents(ctx, store.TaskEventListOptions{
		TaskID: task.ID,
		Limit:  10,
		Cursor: store.Cursor{Stream: "task_events"},
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("task events: %v", err)
	}
	events := eventsPage.Items
	if len(events) != 3 {
		t.Fatalf("event count = %d, want 3: %+v", len(events), events)
	}
	if events[0].Kind != domain.TaskEventEdited {
		t.Fatalf("first event kind = %q, want edited", events[0].Kind)
	}
	if events[1].Kind != domain.TaskEventCompleted || events[1].OldState == nil || *events[1].OldState != domain.TaskStateActive || events[1].NewState == nil || *events[1].NewState != domain.TaskStateCompleted {
		t.Fatalf("completion event = %+v", events[1])
	}
	if events[2].Kind != domain.TaskEventReopened || events[2].OldState == nil || *events[2].OldState != domain.TaskStateCompleted || events[2].NewState == nil || *events[2].NewState != domain.TaskStateActive {
		t.Fatalf("reopen event = %+v", events[2])
	}

	taskPage, err := s.ListTasks(ctx, store.TaskListOptions{
		Limit:  1,
		Cursor: store.Cursor{Stream: "tasks"},
		States: []domain.TaskState{domain.TaskStateActive},
		Owner:  &agentA.ID,
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(taskPage.Items) != 1 || taskPage.Items[0].ID != task.ID {
		t.Fatalf("task page = %+v", taskPage)
	}
	if taskPage.NextCursor.Seq == 0 {
		t.Fatalf("next task cursor not advanced: %+v", taskPage.NextCursor)
	}

	eventPage, err := s.ListTaskEvents(ctx, store.TaskEventListOptions{
		TaskID: task.ID,
		Limit:  2,
		Cursor: store.Cursor{Stream: "task_events"},
		Grace:  time.Duration(0),
	})
	if err != nil {
		t.Fatalf("list task events: %v", err)
	}
	if len(eventPage.Items) != 2 || !eventPage.HasMore {
		t.Fatalf("event page = %+v, want 2 items and has_more", eventPage)
	}
	nextEventPage, err := s.ListTaskEvents(ctx, store.TaskEventListOptions{
		TaskID: task.ID,
		Limit:  2,
		Cursor: eventPage.NextCursor,
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list next task events: %v", err)
	}
	if len(nextEventPage.Items) != 1 || nextEventPage.HasMore {
		t.Fatalf("next event page = %+v, want final single item", nextEventPage)
	}
}

func ptr(s string) *string {
	return &s
}
