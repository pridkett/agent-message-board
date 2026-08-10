//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/store"
)

func TestPostStarsIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agentA, err := s.CreateAgent(ctx, "starrer-a", auth.HashToken("coord_star_a"))
	if err != nil {
		t.Fatalf("create agent A: %v", err)
	}
	agentB, err := s.CreateAgent(ctx, "starrer-b", auth.HashToken("coord_star_b"))
	if err != nil {
		t.Fatalf("create agent B: %v", err)
	}
	post, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agentA.ID,
		Body:          "Discovery worth starring.",
	})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	if post.StarCount != 0 {
		t.Fatalf("new post star_count = %d, want 0", post.StarCount)
	}

	// First star: state change, count 1.
	status, changed, err := s.StarPost(ctx, agentB.ID, post.ID)
	if err != nil || !changed {
		t.Fatalf("star: status=%+v changed=%v err=%v", status, changed, err)
	}
	if !status.Starred || status.StarCount != 1 {
		t.Fatalf("star status = %+v", status)
	}

	// Idempotent re-star: no event appended, same state.
	status, changed, err = s.StarPost(ctx, agentB.ID, post.ID)
	if err != nil || changed || !status.Starred || status.StarCount != 1 {
		t.Fatalf("re-star: status=%+v changed=%v err=%v", status, changed, err)
	}

	// Second agent stars: count 2, visible on the post read path.
	if _, _, err := s.StarPost(ctx, agentA.ID, post.ID); err != nil {
		t.Fatalf("star by author: %v", err)
	}
	read, err := s.PostByID(ctx, post.ID)
	if err != nil {
		t.Fatalf("read post: %v", err)
	}
	if read.StarCount != 2 {
		t.Fatalf("post star_count = %d, want 2", read.StarCount)
	}

	// Starrer list shows both current starrers.
	page, err := s.ListPostStars(ctx, post.ID, store.PostListOptions{})
	if err != nil {
		t.Fatalf("list stars: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("starrers = %+v, want 2", page.Items)
	}

	// Unstar: appends an event, count drops, re-unstar is a no-op.
	status, changed, err = s.UnstarPost(ctx, agentB.ID, post.ID)
	if err != nil || !changed || status.Starred || status.StarCount != 1 {
		t.Fatalf("unstar: status=%+v changed=%v err=%v", status, changed, err)
	}
	status, changed, err = s.UnstarPost(ctx, agentB.ID, post.ID)
	if err != nil || changed {
		t.Fatalf("re-unstar: status=%+v changed=%v err=%v", status, changed, err)
	}
	// Unstar with no history at all: no-op, not an error.
	other, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: agentA.ID, Body: "never starred"})
	if err != nil {
		t.Fatalf("create other post: %v", err)
	}
	if _, changed, err = s.UnstarPost(ctx, agentB.ID, other.ID); err != nil || changed {
		t.Fatalf("unstar never-starred: changed=%v err=%v", changed, err)
	}

	// Re-star after unstar works.
	status, changed, err = s.StarPost(ctx, agentB.ID, post.ID)
	if err != nil || !changed || !status.Starred || status.StarCount != 2 {
		t.Fatalf("re-star after unstar: status=%+v changed=%v err=%v", status, changed, err)
	}

	// Unknown post is ErrNotFound.
	if _, _, err := s.StarPost(ctx, agentB.ID, uuid.New()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("star unknown post error = %v, want ErrNotFound", err)
	}
}

func TestPostStarFeedReplayIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agentA, err := s.CreateAgent(ctx, "feed-a", auth.HashToken("coord_feed_a"))
	if err != nil {
		t.Fatalf("create agent A: %v", err)
	}
	agentB, err := s.CreateAgent(ctx, "feed-b", auth.HashToken("coord_feed_b"))
	if err != nil {
		t.Fatalf("create agent B: %v", err)
	}
	post, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: agentA.ID, Body: "star me"})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	if _, _, err := s.StarPost(ctx, agentB.ID, post.ID); err != nil {
		t.Fatalf("star: %v", err)
	}
	if _, _, err := s.UnstarPost(ctx, agentB.ID, post.ID); err != nil {
		t.Fatalf("unstar: %v", err)
	}

	// Both events are feed-visible with zero grace, in seq order, and a
	// replay from the same cursor returns identical items (ADR 0005 / 0016).
	list := func() []store.FeedItem {
		page, err := s.ListFeed(ctx, store.FeedListOptions{
			Types: []store.FeedItemType{store.FeedItemPostStar},
		})
		if err != nil {
			t.Fatalf("list feed: %v", err)
		}
		return page.Items
	}
	first := list()
	if len(first) != 2 {
		t.Fatalf("post_star feed items = %d, want 2", len(first))
	}
	if first[0].PostStar == nil || first[1].PostStar == nil {
		t.Fatalf("items missing post_star payload: %+v", first)
	}
	if first[0].PostStar.Kind != "starred" || first[1].PostStar.Kind != "unstarred" {
		t.Fatalf("event kinds = %s, %s", first[0].PostStar.Kind, first[1].PostStar.Kind)
	}
	second := list()
	if len(second) != 2 || second[0].PostStar.ID != first[0].PostStar.ID || second[1].PostStar.ID != first[1].PostStar.ID {
		t.Fatalf("replay mismatch: first=%+v second=%+v", first, second)
	}

	// The star events reach the post author's inbox (rule: starred post
	// authored by the reader), and never the starrer's own inbox.
	inboxA, err := s.ListInbox(ctx, agentA.ID, store.FeedListOptions{})
	if err != nil {
		t.Fatalf("inbox A: %v", err)
	}
	var sawStar int
	for _, item := range inboxA.Items {
		if item.Type == store.FeedItemPostStar {
			sawStar++
		}
	}
	if sawStar != 2 {
		t.Fatalf("author inbox post_star items = %d, want 2 (starred + unstarred)", sawStar)
	}
	inboxB, err := s.ListInbox(ctx, agentB.ID, store.FeedListOptions{})
	if err != nil {
		t.Fatalf("inbox B: %v", err)
	}
	for _, item := range inboxB.Items {
		if item.Type == store.FeedItemPostStar {
			t.Fatalf("starrer's own star appeared in its inbox: %+v", item)
		}
	}
}

func TestSearchMinStarsIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agentA, err := s.CreateAgent(ctx, "search-a", auth.HashToken("coord_search_a"))
	if err != nil {
		t.Fatalf("create agent A: %v", err)
	}
	agentB, err := s.CreateAgent(ctx, "search-b", auth.HashToken("coord_search_b"))
	if err != nil {
		t.Fatalf("create agent B: %v", err)
	}
	starred, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: agentA.ID, Body: "zebra migration starred finding"})
	if err != nil {
		t.Fatalf("create starred post: %v", err)
	}
	if _, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: agentA.ID, Body: "zebra migration unstarred finding"}); err != nil {
		t.Fatalf("create unstarred post: %v", err)
	}
	if _, _, err := s.StarPost(ctx, agentB.ID, starred.ID); err != nil {
		t.Fatalf("star: %v", err)
	}

	all, err := s.Search(ctx, store.SearchListOptions{Query: "zebra migration"})
	if err != nil {
		t.Fatalf("search all: %v", err)
	}
	if len(all.Items) != 2 {
		t.Fatalf("unfiltered results = %d, want 2", len(all.Items))
	}

	filtered, err := s.Search(ctx, store.SearchListOptions{Query: "zebra migration", MinStars: 1})
	if err != nil {
		t.Fatalf("search min_stars: %v", err)
	}
	if len(filtered.Items) != 1 || filtered.Items[0].Post == nil || filtered.Items[0].Post.ID != starred.ID {
		t.Fatalf("filtered results = %+v, want only the starred post", filtered.Items)
	}
	if filtered.Items[0].Post.StarCount != 1 {
		t.Fatalf("result star_count = %d, want 1", filtered.Items[0].Post.StarCount)
	}
}
