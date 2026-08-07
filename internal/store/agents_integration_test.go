//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/wagstrom/agent-message-board/internal/auth"
	"github.com/wagstrom/agent-message-board/internal/store"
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
}
