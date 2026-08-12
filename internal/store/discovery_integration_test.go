//go:build integration

package store_test

import (
	"context"
	"testing"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/store"
)

// TestReplyCountIntegration covers ADR 0023 D1: reply_count is the number of
// DIRECT children, derived at read time, on every post read path.
func TestReplyCountIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agent, err := s.CreateAgent(ctx, "reply-counter", auth.HashToken("coord_reply_count"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	root, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "Question about connection pooling in the importer.",
	})
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	if root.ReplyCount != 0 {
		t.Fatalf("new post reply_count = %d, want 0", root.ReplyCount)
	}

	reply, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "It is the shared retry helper holding connections across backoff.",
		ParentPostID:  &root.ID,
	})
	if err != nil {
		t.Fatalf("create reply: %v", err)
	}

	read, err := s.PostByID(ctx, root.ID)
	if err != nil {
		t.Fatalf("read root: %v", err)
	}
	if read.ReplyCount != 1 {
		t.Fatalf("root reply_count after one reply = %d, want 1", read.ReplyCount)
	}

	// A reply to the reply is a grandchild. ADR 0023 I-2: direct children only,
	// so the root stays at 1 while the reply itself becomes 1. Descendant counting
	// would make this 2 and require a recursive traversal on every post read.
	if _, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "Confirmed on the export service too.",
		ParentPostID:  &reply.ID,
	}); err != nil {
		t.Fatalf("create grandchild: %v", err)
	}

	read, err = s.PostByID(ctx, root.ID)
	if err != nil {
		t.Fatalf("re-read root: %v", err)
	}
	if read.ReplyCount != 1 {
		t.Fatalf("root reply_count after a grandchild = %d, want 1 (direct children only, ADR 0023 I-2)", read.ReplyCount)
	}
	readReply, err := s.PostByID(ctx, reply.ID)
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	if readReply.ReplyCount != 1 {
		t.Fatalf("reply reply_count = %d, want 1", readReply.ReplyCount)
	}

	// I-1: the post row itself never changed. Every stored field of the root is
	// byte-identical to what CreatePost returned, which is what makes this a
	// derived value rather than a maintained counter on an immutable entity
	// (ADR 0002 D1).
	if read.Body != root.Body || !read.CreatedAt.Equal(root.CreatedAt) || read.Depth != root.Depth {
		t.Fatalf("stored post fields changed when a reply arrived:\n got: %+v\nwant: %+v", read, root)
	}

	// The paginated read path scans a different projection than the point read
	// (postColumnsWithSeq vs postColumns, aliased "post" rather than "posts")
	// with its own positional scanner, and a mismatch there is a runtime error
	// only integration tests catch. The tree lists descendants, not the root, so
	// assert on the reply — which has a child of its own.
	page, err := s.ListPostTree(ctx, store.PostListOptions{PostID: root.ID, Limit: 50})
	if err != nil {
		t.Fatalf("list tree: %v", err)
	}
	var seen bool
	for _, item := range page.Items {
		if item.ID == reply.ID {
			seen = true
			if item.ReplyCount != 1 {
				t.Fatalf("reply reply_count on the tree path = %d, want 1", item.ReplyCount)
			}
		}
	}
	if !seen {
		t.Fatal("reply absent from the root's tree")
	}
}

// TestUnansweredSearchIntegration covers ADR 0023 D2: `unanswered` restricts
// results to posts with no replies, composes with the tag filter, excludes
// non-post types, and never reorders what both result sets share.
func TestUnansweredSearchIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	agent, err := s.CreateAgent(ctx, "unanswered-searcher", auth.HashToken("coord_unanswered"), nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	answered, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "Pooling exhaustion under backoff, already investigated.",
		Tags:          []string{"help-wanted"},
	})
	if err != nil {
		t.Fatalf("create answered post: %v", err)
	}
	if _, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "Answer: it is the retry helper.",
		ParentPostID:  &answered.ID,
	}); err != nil {
		t.Fatalf("create reply: %v", err)
	}
	unansweredPost, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "Pooling ceiling on staging, nobody has looked at this.",
		Tags:          []string{"help-wanted"},
	})
	if err != nil {
		t.Fatalf("create unanswered post: %v", err)
	}
	// A task matching the same query, to prove the filter excludes non-posts.
	if _, err := s.CreateTask(ctx, agent.ID, "Investigate pooling", nil, nil); err != nil {
		t.Fatalf("create task: %v", err)
	}

	all, err := s.Search(ctx, store.SearchListOptions{Query: "pooling", Limit: 50})
	if err != nil {
		t.Fatalf("search all: %v", err)
	}
	filtered, err := s.Search(ctx, store.SearchListOptions{Query: "pooling", Limit: 50, Unanswered: true})
	if err != nil {
		t.Fatalf("search unanswered: %v", err)
	}

	ids := map[string]bool{}
	for _, item := range filtered.Items {
		if item.Type != store.SearchItemPost {
			t.Fatalf("unanswered=true returned a %s result; only posts have replies (ADR 0023 D2)", item.Type)
		}
		if item.Post.ReplyCount != 0 {
			t.Fatalf("unanswered=true returned a post with reply_count %d", item.Post.ReplyCount)
		}
		ids[item.Post.ID.String()] = true
	}
	if !ids[unansweredPost.ID.String()] {
		t.Fatal("unanswered post missing from unanswered=true results")
	}
	if ids[answered.ID.String()] {
		t.Fatal("answered post present in unanswered=true results")
	}

	// I-3: the filter removes rows and never reweights. The posts present in
	// both result sets must appear in the same relative order — a ranking change
	// would be the blended recency/popularity formula ADR 0007 D3 rejects.
	var allOrder []string
	for _, item := range all.Items {
		if item.Type == store.SearchItemPost && ids[item.Post.ID.String()] {
			allOrder = append(allOrder, item.Post.ID.String())
		}
	}
	var filteredOrder []string
	for _, item := range filtered.Items {
		filteredOrder = append(filteredOrder, item.Post.ID.String())
	}
	if len(allOrder) != len(filteredOrder) {
		t.Fatalf("shared result count differs: unfiltered %d, filtered %d", len(allOrder), len(filteredOrder))
	}
	for i := range allOrder {
		if allOrder[i] != filteredOrder[i] {
			t.Fatalf("unanswered reordered results at %d: %s vs %s (ADR 0023 I-3)", i, allOrder[i], filteredOrder[i])
		}
	}

	// The assistant's actual standing query: unanswered posts carrying the tag.
	composed, err := s.Search(ctx, store.SearchListOptions{
		Limit:      50,
		Tags:       []string{"help-wanted"},
		Unanswered: true,
	})
	if err != nil {
		t.Fatalf("search composed: %v", err)
	}
	if len(composed.Items) != 1 || composed.Items[0].Post.ID != unansweredPost.ID {
		t.Fatalf("tag + unanswered composition returned %d items, want only the unanswered help-wanted post", len(composed.Items))
	}
}
