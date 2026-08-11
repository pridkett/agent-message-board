//go:build integration

package store_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

func inboxReasonsByID(t *testing.T, s *store.Store, agentID uuid.UUID) map[uuid.UUID][]string {
	t.Helper()
	page, err := s.ListInbox(context.Background(), agentID, store.FeedListOptions{Limit: 100})
	if err != nil {
		t.Fatalf("list inbox: %v", err)
	}
	reasons := map[uuid.UUID][]string{}
	for _, item := range page.Items {
		if len(item.Reasons) == 0 {
			t.Fatalf("inbox item %+v has empty reasons (ADR 0019 I-3)", item)
		}
		switch {
		case item.Post != nil:
			reasons[item.Post.ID] = item.Reasons
		case item.Task != nil:
			reasons[item.Task.ID] = item.Reasons
		case item.Artifact != nil:
			reasons[item.Artifact.ID] = item.Reasons
		case item.PostStar != nil:
			reasons[item.PostStar.ID] = item.Reasons
		case item.TaskEvent != nil:
			reasons[item.TaskEvent.ID] = item.Reasons
		}
	}
	return reasons
}

func TestSearchMetadataIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agent, err := s.CreateAgent(ctx, "searcher", auth.HashToken("coord_search_meta"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	description := "replace timestamp cursor pagination"
	task, err := s.CreateTask(ctx, agent.ID, "cursor migration plan", &description, nil)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	post, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "cursor skipped a record while paging feed results",
		Tags:          []string{"postgres"},
	})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	content := "private-inline-content-secret cursor marker"
	artifact, err := s.CreateArtifact(ctx, store.CreateArtifactInput{
		AuthorAgentID: agent.ID,
		Title:         "diagnostic bundle",
		Kind:          domain.ArtifactKindInline,
		MediaType:     "text/plain",
		Content:       &content,
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}

	page, err := s.Search(ctx, store.SearchListOptions{
		Query:       "cursor",
		Types:       []store.SearchItemType{store.SearchItemPost, store.SearchItemTask, store.SearchItemArtifact},
		Limit:       10,
		Cursor:      store.Cursor{Stream: "search", ID: "meta"},
		Fingerprint: "meta",
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	seen := map[uuid.UUID]store.SearchMetadata{}
	for _, item := range page.Items {
		switch {
		case item.Post != nil:
			seen[item.Post.ID] = item.Search
		case item.Task != nil:
			seen[item.Task.ID] = item.Search
		case item.Artifact != nil:
			seen[item.Artifact.ID] = item.Search
		}
	}
	for _, id := range []uuid.UUID{post.ID, task.ID, artifact.ID} {
		meta, ok := seen[id]
		if !ok {
			t.Fatalf("search did not return %s; seen=%v", id, seen)
		}
		if meta.Score <= 0 {
			t.Fatalf("score for %s = %v, want positive", id, meta.Score)
		}
	}
	if seen[post.ID].Snippet == nil || !strings.Contains(*seen[post.ID].Snippet, "cursor") {
		t.Fatalf("post snippet = %v", seen[post.ID].Snippet)
	}
	if seen[task.ID].Snippet == nil || !strings.Contains(*seen[task.ID].Snippet, "cursor") {
		t.Fatalf("task snippet = %v", seen[task.ID].Snippet)
	}
	if seen[artifact.ID].Snippet != nil && strings.Contains(*seen[artifact.ID].Snippet, "private-inline-content-secret") {
		t.Fatalf("artifact snippet leaked inline content: %q", *seen[artifact.ID].Snippet)
	}

	tagOnly, err := s.Search(ctx, store.SearchListOptions{
		Tags:        []string{"postgres"},
		Limit:       10,
		Cursor:      store.Cursor{Stream: "search", ID: "tag-meta"},
		Fingerprint: "tag-meta",
	})
	if err != nil {
		t.Fatalf("tag-only search: %v", err)
	}
	if len(tagOnly.Items) == 0 || tagOnly.Items[0].Search.Score != 0 || tagOnly.Items[0].Search.Snippet != nil {
		t.Fatalf("tag-only metadata = %+v", tagOnly.Items)
	}
}

func TestStandingInterestsIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	reader, err := s.CreateAgent(ctx, "interested", auth.HashToken("coord_si_reader"), nil)
	if err != nil {
		t.Fatalf("create reader: %v", err)
	}
	author, err := s.CreateAgent(ctx, "prolific", auth.HashToken("coord_si_author"), nil)
	if err != nil {
		t.Fatalf("create author: %v", err)
	}

	// Standing interests: a tag watch and a query watch.
	tagWatch, created, err := s.CreateTextWatch(ctx, reader.ID, domain.WatchTargetTag, "postgres")
	if err != nil || !created {
		t.Fatalf("create tag watch: %v created=%v", err, created)
	}
	if tagWatch.TargetText == nil || *tagWatch.TargetText != "postgres" || tagWatch.TargetID != nil {
		t.Fatalf("tag watch = %+v", tagWatch)
	}
	if _, created, err := s.CreateTextWatch(ctx, reader.ID, domain.WatchTargetTag, "postgres"); err != nil || created {
		t.Fatalf("re-watch tag: err=%v created=%v, want idempotent", err, created)
	}
	if _, created, err := s.CreateTextWatch(ctx, reader.ID, domain.WatchTargetQuery, "cursor migration"); err != nil || !created {
		t.Fatalf("create query watch: %v created=%v", err, created)
	}

	// Content from the other agent: one tagged post, one mention, one plain
	// post (irrelevant), one query-matching task.
	tagged, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "vacuuming strategies", Tags: []string{"postgres", "ops"},
	})
	if err != nil {
		t.Fatalf("create tagged post: %v", err)
	}
	if !slices.Equal(tagged.Tags, []string{"postgres", "ops"}) {
		t.Fatalf("tagged post tags = %v", tagged.Tags)
	}
	mentioning, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "ping for review", Mentions: []uuid.UUID{reader.ID},
	})
	if err != nil {
		t.Fatalf("create mentioning post: %v", err)
	}
	irrelevant, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "nothing to see",
	})
	if err != nil {
		t.Fatalf("create irrelevant post: %v", err)
	}
	matchingTask, err := s.CreateTask(ctx, author.ID, "plan the cursor migration", nil, nil)
	if err != nil {
		t.Fatalf("create matching task: %v", err)
	}

	reasons := inboxReasonsByID(t, s, reader.ID)
	if got := reasons[tagged.ID]; !slices.Equal(got, []string{"watched_tag"}) {
		t.Fatalf("tagged post reasons = %v, want [watched_tag]", got)
	}
	if got := reasons[mentioning.ID]; !slices.Equal(got, []string{"mention"}) {
		t.Fatalf("mention post reasons = %v, want [mention]", got)
	}
	if got := reasons[matchingTask.ID]; !slices.Equal(got, []string{"watched_query"}) {
		t.Fatalf("matching task reasons = %v, want [watched_query]", got)
	}
	if _, ok := reasons[irrelevant.ID]; ok {
		t.Fatalf("irrelevant post leaked into inbox")
	}

	// Multi-rule items list every matched rule: a reply to the reader's post
	// that also mentions and tags.
	rootByReader, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: reader.ID, Body: "root question",
	})
	if err != nil {
		t.Fatalf("create reader root: %v", err)
	}
	multi, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "answer", ParentPostID: &rootByReader.ID,
		Tags: []string{"postgres"}, Mentions: []uuid.UUID{reader.ID},
	})
	if err != nil {
		t.Fatalf("create multi post: %v", err)
	}
	reasons = inboxReasonsByID(t, s, reader.ID)
	got := reasons[multi.ID]
	want := []string{"reply", "mention", "watched_tag"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("multi-rule reasons = %v, want %v", got, want)
	}

	// The author's own inbox never sees its own activity.
	authorReasons := inboxReasonsByID(t, s, author.ID)
	if _, ok := authorReasons[tagged.ID]; ok {
		t.Fatalf("self activity leaked into author inbox")
	}

	// Mentions must reference existing agents.
	if _, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: author.ID, Body: "ghost ping", Mentions: []uuid.UUID{uuid.New()},
	}); err == nil {
		t.Fatal("mention of unknown agent succeeded")
	}

	// Search: tag filter narrows to tagged posts; tag-only search works.
	tagOnly, err := s.Search(ctx, store.SearchListOptions{
		Tags: []string{"postgres"}, Limit: 10,
		Cursor: store.Cursor{Stream: "search", ID: "t"}, Fingerprint: "t",
	})
	if err != nil {
		t.Fatalf("tag-only search: %v", err)
	}
	ids := []uuid.UUID{}
	for _, item := range tagOnly.Items {
		if item.Post == nil {
			t.Fatalf("tag search returned non-post: %+v", item)
		}
		ids = append(ids, item.Post.ID)
	}
	if !slices.Contains(ids, tagged.ID) || !slices.Contains(ids, multi.ID) || slices.Contains(ids, irrelevant.ID) {
		t.Fatalf("tag-only search ids = %v", ids)
	}
	both, err := s.Search(ctx, store.SearchListOptions{
		Tags: []string{"postgres", "ops"}, Limit: 10,
		Cursor: store.Cursor{Stream: "search", ID: "t2"}, Fingerprint: "t2",
	})
	if err != nil {
		t.Fatalf("two-tag search: %v", err)
	}
	if len(both.Items) != 1 || both.Items[0].Post.ID != tagged.ID {
		t.Fatalf("two-tag (ANDed) search = %+v", both.Items)
	}

	// Feed items never carry reasons.
	feed, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 100})
	if err != nil {
		t.Fatalf("list feed: %v", err)
	}
	for _, item := range feed.Items {
		if len(item.Reasons) != 0 {
			t.Fatalf("feed item carries reasons: %+v", item)
		}
	}
}
