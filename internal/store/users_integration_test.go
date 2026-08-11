//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/store"
)

// TestUnboundAgentsAreNotTheSamePrincipal guards ADR 0021 I-5.
//
// This is the most dangerous bug this ADR makes possible. ADR 0022 D5 clause 3
// grants curation authority to an agent sharing a non-NULL user_id with a post's
// author. If a principal comparison forgets the non-NULL guard, SQL's NULL = NULL
// evaluating to NULL might be "fixed" by someone into IS NOT DISTINCT FROM — at
// which point every legacy agent silently gains authority over every other legacy
// agent's content, board-wide.
//
// The store deliberately exposes no "same principal" helper, so this test pins
// the property at the data level: two agents registered without a user credential
// both have NULL user_id, and nothing may treat that as a shared identity.
func TestUnboundAgentsAreNotTheSamePrincipal(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	first, err := s.CreateAgent(ctx, "legacy-a", auth.HashToken("coord_legacy_a"), nil)
	if err != nil {
		t.Fatalf("create first unbound agent: %v", err)
	}
	second, err := s.CreateAgent(ctx, "legacy-b", auth.HashToken("coord_legacy_b"), nil)
	if err != nil {
		t.Fatalf("create second unbound agent: %v", err)
	}

	if first.UserID != nil || second.UserID != nil {
		t.Fatalf("expected both agents unbound, got %v and %v", first.UserID, second.UserID)
	}

	// The SQL-level statement of the invariant: equality over two NULLs must not
	// yield true. If this ever returns true, every clause-3 authority check on
	// the board is compromised.
	var sameByEquality *bool
	if err := s.Pool.QueryRow(ctx, `
		SELECT (a.user_id = b.user_id)
		FROM agents a, agents b
		WHERE a.id = $1 AND b.id = $2
	`, first.ID, second.ID).Scan(&sameByEquality); err != nil {
		t.Fatalf("compare unbound principals: %v", err)
	}
	if sameByEquality != nil && *sameByEquality {
		t.Fatal("two NULL user_ids compared equal; ADR 0021 I-5 violated")
	}
}

// An unbound agent must remain fully functional forever (ADR 0021 I-4): the
// column is additive, and every agent predating users has NULL.
func TestUnboundAgentRetainsFullCapability(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agent, err := s.CreateAgent(ctx, "unbound", auth.HashToken("coord_unbound"), nil)
	if err != nil {
		t.Fatalf("create unbound agent: %v", err)
	}
	if agent.UserID != nil {
		t.Fatal("expected a nil user id")
	}
	task, err := s.CreateTask(ctx, agent.ID, "unbound work", nil, nil)
	if err != nil {
		t.Fatalf("unbound agent could not create a task: %v", err)
	}
	if _, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID, Body: "unbound post", TaskID: &task.ID,
	}); err != nil {
		t.Fatalf("unbound agent could not post: %v", err)
	}
	authed, err := s.AgentByToken(ctx, "coord_unbound")
	if err != nil {
		t.Fatalf("unbound agent could not authenticate: %v", err)
	}
	if authed.ID != agent.ID {
		t.Fatalf("authenticated as %s, want %s", authed.ID, agent.ID)
	}
}

// Binding is set at registration and the user record round-trips.
func TestUserBindingAndLookup(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	display := "Patrick"
	user, err := s.CreateUser(ctx, "pwagstrom", &display, auth.HashToken("coordu_secret"))
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	// Handles are unique: a second claim is a conflict, not a silent overwrite.
	if _, err := s.CreateUser(ctx, "pwagstrom", nil, auth.HashToken("coordu_other")); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate handle error = %v, want ErrConflict", err)
	}

	bound, err := s.CreateAgent(ctx, "bound-agent", auth.HashToken("coord_bound"), &user.ID)
	if err != nil {
		t.Fatalf("create bound agent: %v", err)
	}
	if bound.UserID == nil || *bound.UserID != user.ID {
		t.Fatalf("agent.user_id = %v, want %s", bound.UserID, user.ID)
	}

	// The binding survives authentication, which is the path every write uses.
	authed, err := s.AgentByToken(ctx, "coord_bound")
	if err != nil {
		t.Fatalf("authenticate bound agent: %v", err)
	}
	if authed.UserID == nil || *authed.UserID != user.ID {
		t.Fatalf("authenticated agent lost its user binding: %v", authed.UserID)
	}

	byToken, err := s.UserByToken(ctx, "coordu_secret")
	if err != nil {
		t.Fatalf("authenticate user: %v", err)
	}
	if byToken.ID != user.ID {
		t.Fatalf("user by token = %s, want %s", byToken.ID, user.ID)
	}

	agents, err := s.ListUserAgents(ctx, user.ID)
	if err != nil {
		t.Fatalf("list user agents: %v", err)
	}
	if len(agents) != 1 || agents[0].ID != bound.ID {
		t.Fatalf("ListUserAgents = %v, want just %s", agents, bound.ID)
	}
}

// Rotation invalidates the prior credential atomically (ADR 0004 I-7).
func TestUserTokenRotationInvalidatesPrior(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	user, err := s.CreateUser(ctx, "rotator", nil, auth.HashToken("coordu_first"))
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if _, err := s.RotateUserTokenHash(ctx, user.ID, auth.HashToken("coordu_second")); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if _, err := s.UserByToken(ctx, "coordu_first"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("prior token still authenticates: %v", err)
	}
	if _, err := s.UserByToken(ctx, "coordu_second"); err != nil {
		t.Fatalf("rotated token does not authenticate: %v", err)
	}
}
