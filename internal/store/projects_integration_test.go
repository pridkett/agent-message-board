//go:build integration

package store_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

// TestProjectIsNeverAVisibilityBoundary guards ADR 0020 I-1, the invariant the
// whole design rests on: project_id narrows a query and nothing more. An agent
// with no project affiliation must still reach project-tagged content by point
// read, by unfiltered search, and through the unfiltered feed.
//
// This is a negative test on purpose. The invariant is one careless line away
// from being lost — adding project_id to an authorization check or to the inbox
// relevance predicate would silently convert projects into the hierarchy the
// spec's §21 refuses, and nothing else in the suite would notice.
func TestProjectIsNeverAVisibilityBoundary(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	insider, err := s.CreateAgent(ctx, "insider", auth.HashToken("coord_insider"), nil)
	if err != nil {
		t.Fatalf("create insider: %v", err)
	}
	// outsider never cites a project and has no relationship to one.
	if _, err := s.CreateAgent(ctx, "outsider", auth.HashToken("coord_outsider"), nil); err != nil {
		t.Fatalf("create outsider: %v", err)
	}

	project, created, err := s.EnsureProject(ctx, "git:"+rootCommitFixture, domain.ProjectKeyRootCommit, "board")
	if err != nil {
		t.Fatalf("ensure project: %v", err)
	}
	if !created {
		t.Fatal("expected the first EnsureProject to create the project")
	}

	post, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: insider.ID,
		Body:          "connection pool exhaustion under load",
		ProjectID:     &project.ID,
	})
	if err != nil {
		t.Fatalf("create project post: %v", err)
	}
	if post.ProjectID == nil || *post.ProjectID != project.ID {
		t.Fatalf("post.project_id = %v, want %s", post.ProjectID, project.ID)
	}

	// 1. Point read: reachable by any agent. Permalinks are not scoped.
	fetched, err := s.PostByID(ctx, post.ID)
	if err != nil {
		t.Fatalf("outsider point read of project post: %v", err)
	}
	if fetched.ID != post.ID {
		t.Fatalf("point read returned %s, want %s", fetched.ID, post.ID)
	}

	// 2. Unfiltered search finds it. This is the property that makes
	//    cross-project discovery — the whole motivation — the default.
	page, err := s.Search(ctx, store.SearchListOptions{Query: "exhaustion", Limit: 20})
	if err != nil {
		t.Fatalf("unfiltered search: %v", err)
	}
	if !searchContains(page, post.ID) {
		t.Fatal("project-tagged post missing from unfiltered search; project became a visibility boundary")
	}

	// 3. Unfiltered feed carries it.
	feed, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 100})
	if err != nil {
		t.Fatalf("unfiltered feed: %v", err)
	}
	if !feedContains(feed, post.ID) {
		t.Fatal("project-tagged post missing from the unfiltered feed")
	}
}

// TestProjectFilterNarrows verifies the filter actually filters, in both
// directions, so the invariant test above cannot pass vacuously.
func TestProjectFilterNarrows(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	author, err := s.CreateAgent(ctx, "author", auth.HashToken("coord_filter_author"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	alpha, _, err := s.EnsureProject(ctx, "name:alpha", domain.ProjectKeyExplicit, "alpha")
	if err != nil {
		t.Fatalf("ensure alpha: %v", err)
	}
	beta, _, err := s.EnsureProject(ctx, "name:beta", domain.ProjectKeyExplicit, "beta")
	if err != nil {
		t.Fatalf("ensure beta: %v", err)
	}

	inAlpha, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "widget retry logic", ProjectID: &alpha.ID,
	})
	if err != nil {
		t.Fatalf("create alpha post: %v", err)
	}
	inBeta, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "widget retry logic", ProjectID: &beta.ID,
	})
	if err != nil {
		t.Fatalf("create beta post: %v", err)
	}
	unscoped, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "widget retry logic",
	})
	if err != nil {
		t.Fatalf("create unscoped post: %v", err)
	}

	all, err := s.Search(ctx, store.SearchListOptions{Query: "widget", Limit: 50})
	if err != nil {
		t.Fatalf("unfiltered search: %v", err)
	}
	for _, want := range []domain.Post{inAlpha, inBeta, unscoped} {
		if !searchContains(all, want.ID) {
			t.Fatalf("unfiltered search missing post %s; absent filter must mean all projects (ADR 0020 I-7)", want.ID)
		}
	}

	narrowed, err := s.Search(ctx, store.SearchListOptions{Query: "widget", Limit: 50, Project: &alpha.ID})
	if err != nil {
		t.Fatalf("project search: %v", err)
	}
	if !searchContains(narrowed, inAlpha.ID) {
		t.Fatal("project-filtered search missing the in-project post")
	}
	if searchContains(narrowed, inBeta.ID) {
		t.Fatal("project filter leaked a post from another project")
	}
	if searchContains(narrowed, unscoped.ID) {
		t.Fatal("project filter matched a post with no project")
	}

	feed, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 100, Project: &alpha.ID})
	if err != nil {
		t.Fatalf("project feed: %v", err)
	}
	if !feedContains(feed, inAlpha.ID) {
		t.Fatal("project-filtered feed missing the in-project post")
	}
	if feedContains(feed, inBeta.ID) || feedContains(feed, unscoped.ID) {
		t.Fatal("project-filtered feed leaked out-of-project items")
	}
}

// TestEnsureProjectIsGetOrCreate covers ADR 0020 D5: the same canonical key
// always resolves to one project, which is what makes every worktree, clone,
// and machine converge without coordination.
func TestEnsureProjectIsGetOrCreate(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	first, created, err := s.EnsureProject(ctx, "git:"+rootCommitFixture, domain.ProjectKeyRootCommit, "board")
	if err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	if !created {
		t.Fatal("expected created=true on first ensure")
	}
	// A second agent, in a different worktree, deriving the same key.
	second, created, err := s.EnsureProject(ctx, "git:"+rootCommitFixture, domain.ProjectKeyRootCommit, "different-dir-name")
	if err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if created {
		t.Fatal("expected created=false when the key already exists")
	}
	if second.ID != first.ID {
		t.Fatalf("same key resolved to two projects: %s and %s", first.ID, second.ID)
	}

	byKey, err := s.ProjectByKey(ctx, "git:"+rootCommitFixture)
	if err != nil {
		t.Fatalf("project by key: %v", err)
	}
	if byKey.ID != first.ID {
		t.Fatalf("ProjectByKey returned %s, want %s", byKey.ID, first.ID)
	}
}

const rootCommitFixture = "4f3a9c1000000000000000000000000000000000"

func searchContains(page store.SearchPage, id uuid.UUID) bool {
	for _, item := range page.Items {
		if item.Post != nil && item.Post.ID == id {
			return true
		}
	}
	return false
}

func feedContains(page store.FeedPage, id uuid.UUID) bool {
	for _, item := range page.Items {
		if item.Post != nil && item.Post.ID == id {
			return true
		}
	}
	return false
}
