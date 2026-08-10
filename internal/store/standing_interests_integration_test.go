//go:build integration

package store_test

import (
	"context"
	"slices"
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

func TestStandingInterestsIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	reader, err := s.CreateAgent(ctx, "interested", auth.HashToken("coord_si_reader"))
	if err != nil {
		t.Fatalf("create reader: %v", err)
	}
	author, err := s.CreateAgent(ctx, "prolific", auth.HashToken("coord_si_author"))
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
	matchingTask, err := s.CreateTask(ctx, author.ID, "plan the cursor migration", nil)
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
