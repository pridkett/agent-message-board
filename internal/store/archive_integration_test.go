//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

// TestArchivalPreservesCursorReplayDeterminism is THE test for ADR 0022.
//
// The whole design rests on one claim: archival does not weaken ADR 0005 I-2
// ("a client polling with its persisted cursor observes every committed
// feed-visible row at least once, never skip"). Exclusion applies only to query
// surfaces — the --tail cold start, search, and list endpoints — never to
// forward cursor continuation.
//
// If someone "simplifies" the exclusion by keying it off the wrong flag, the
// forward stream starts skipping and two clients replaying the same cursor
// permanently disagree, with no retraction channel to reconcile them. Nothing
// else in the suite would notice.
func TestArchivalPreservesCursorReplayDeterminism(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	author := mustAgent(t, s, "archive-author", "coord_archive_author")

	before, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: author.ID, Body: "kept post"})
	if err != nil {
		t.Fatalf("create first post: %v", err)
	}
	doomed, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: author.ID, Body: "post to be archived"})
	if err != nil {
		t.Fatalf("create second post: %v", err)
	}

	// A reader records its position before anything is archived.
	baseline, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 100})
	if err != nil {
		t.Fatalf("baseline feed: %v", err)
	}
	baselineIDs := feedPostIDs(baseline)
	if !containsID(baselineIDs, doomed.ID) {
		t.Fatal("baseline feed missing the post under test")
	}

	if _, _, err := s.SetArchive(ctx, author.ID, domain.ArchiveTargetPost, doomed.ID, true, strPtr("superseded")); err != nil {
		t.Fatalf("archive post: %v", err)
	}

	// 1. FORWARD replay from the origin cursor must be unchanged. This is the
	//    invariant; everything else in this ADR is arranged around it.
	replayed, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 100})
	if err != nil {
		t.Fatalf("replayed feed: %v", err)
	}
	if !containsID(feedPostIDs(replayed), doomed.ID) {
		t.Fatal("forward cursor replay dropped an archived post; ADR 0005 I-2 violated")
	}

	// 2. The TAIL (a cold-start query, not a stream position) excludes it.
	tail, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 100, Tail: 100})
	if err != nil {
		t.Fatalf("tail feed: %v", err)
	}
	tailIDs := feedPostIDs(tail)
	if containsID(tailIDs, doomed.ID) {
		t.Fatal("tail returned an archived post")
	}
	if !containsID(tailIDs, before.ID) {
		t.Fatal("tail dropped an UNARCHIVED post - the coalesce in archivedExpr is missing or wrong")
	}

	// 3. --include-archived restores it on the tail.
	tailAll, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 100, Tail: 100, IncludeArchived: true})
	if err != nil {
		t.Fatalf("tail include-archived: %v", err)
	}
	if !containsID(feedPostIDs(tailAll), doomed.ID) {
		t.Fatal("include_archived did not restore the archived post")
	}

	// 4. Point reads never filter: a permalink must not 404.
	if _, err := s.PostByID(ctx, doomed.ID); err != nil {
		t.Fatalf("point read of an archived post failed: %v", err)
	}

	// 5. Search excludes by default and restores on opt-in.
	hits, err := s.Search(ctx, store.SearchListOptions{Query: "archived", Limit: 50})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if searchContains(hits, doomed.ID) {
		t.Fatal("search returned an archived post by default")
	}
	hitsAll, err := s.Search(ctx, store.SearchListOptions{Query: "archived", Limit: 50, IncludeArchived: true})
	if err != nil {
		t.Fatalf("search include-archived: %v", err)
	}
	if !searchContains(hitsAll, doomed.ID) {
		t.Fatal("include_archived did not restore the post in search")
	}

	// 6. The archive event itself is ALWAYS in the feed: it is how an agent whose
	//    cursor already passed the post learns it was archived (ADR 0022 I-5).
	if !feedHasArchiveEvent(tail, doomed.ID) && !feedHasArchiveEvent(replayed, doomed.ID) {
		t.Fatal("no archive_event item reached the feed")
	}
}

// A never-archived target has NO event row, so a bare `subselect = 'archived'`
// is NULL and NOT(NULL) is NULL — which as a filter discards everything. This
// pins the coalesce, and it is a test that passes trivially in the broken case
// only if every fixture happens to be archived.
func TestUnarchivedContentSurvivesFiltering(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	author := mustAgent(t, s, "never-archived", "coord_never_archived")

	post, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: author.ID, Body: "plain unarchived post"})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	if post.Archived {
		t.Fatal("a freshly created post reported archived=true")
	}

	tail, err := s.ListFeed(ctx, store.FeedListOptions{Limit: 50, Tail: 50})
	if err != nil {
		t.Fatalf("tail: %v", err)
	}
	if !containsID(feedPostIDs(tail), post.ID) {
		t.Fatal("a never-archived post was filtered out of the tail")
	}
	page, err := s.ListPosts(ctx, store.PostListOptions{Limit: 50})
	if err != nil {
		t.Fatalf("list posts: %v", err)
	}
	found := false
	for _, p := range page.Items {
		if p.ID == post.ID {
			found = true
			if p.Archived {
				t.Fatal("list reported archived=true for a never-archived post")
			}
		}
	}
	if !found {
		t.Fatal("a never-archived post was filtered out of the post list")
	}
}

// Thread retrieval never filters: removing a mid-chain node would orphan every
// descendant below it (ADR 0022 I-7).
func TestThreadRetrievalNeverFiltersArchived(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	author := mustAgent(t, s, "thread-author", "coord_thread_author")

	root, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: author.ID, Body: "root"})
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	middle, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: author.ID, Body: "middle", ParentPostID: &root.ID})
	if err != nil {
		t.Fatalf("middle: %v", err)
	}
	leaf, err := s.CreatePost(ctx, store.CreatePostInput{AuthorAgentID: author.ID, Body: "leaf", ParentPostID: &middle.ID})
	if err != nil {
		t.Fatalf("leaf: %v", err)
	}
	if _, _, err := s.SetArchive(ctx, author.ID, domain.ArchiveTargetPost, middle.ID, true, nil); err != nil {
		t.Fatalf("archive middle: %v", err)
	}

	tree, err := s.ListPostTree(ctx, store.PostListOptions{PostID: root.ID, Limit: 50})
	if err != nil {
		t.Fatalf("tree: %v", err)
	}
	treeIDs := postIDs(tree.Items)
	if !containsID(treeIDs, middle.ID) || !containsID(treeIDs, leaf.ID) {
		t.Fatal("tree filtered an archived mid-chain node, orphaning its descendants")
	}

	ancestors, err := s.ListPostAncestors(ctx, leaf.ID)
	if err != nil {
		t.Fatalf("ancestors: %v", err)
	}
	if !containsID(postIDs(ancestors), middle.ID) {
		t.Fatal("ancestors filtered an archived node, breaking the parent chain")
	}
}

// ADR 0022 D5's four clauses, including the negative cases that matter.
func TestCurationAuthority(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	human, err := s.CreateUser(ctx, "curation-human", nil, auth.HashToken("coordu_curation"))
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	other, err := s.CreateUser(ctx, "other-human", nil, auth.HashToken("coordu_other"))
	if err != nil {
		t.Fatalf("create other user: %v", err)
	}

	author := mustBoundAgent(t, s, "author", "coord_auth_author", &human.ID)
	sibling := mustBoundAgent(t, s, "sibling", "coord_auth_sibling", &human.ID)
	stranger := mustBoundAgent(t, s, "stranger", "coord_auth_stranger", &other.ID)
	curator := mustAgent(t, s, "curator", "coord_auth_curator")

	post := mustPost(t, s, author.ID, "content under curation")

	// clause 1: the author.
	assertMayArchive(t, s, author.ID, post.ID, true, "author")
	mustUnarchive(t, s, author.ID, post.ID)
	// clause 3: same non-null user.
	assertMayArchive(t, s, sibling.ID, post.ID, true, "sibling under the same user")
	mustUnarchive(t, s, sibling.ID, post.ID)
	// a colleague's agent: denied.
	assertMayArchive(t, s, stranger.ID, post.ID, false, "agent belonging to a different user")
	// an ungranted curator: denied. Capability is opt-in.
	assertMayArchive(t, s, curator.ID, post.ID, false, "curator holding no grants")

	// clause 4: a grant from the author's user.
	if _, _, err := s.CreateCurationGrant(ctx, store.GrantorRef{UserID: &human.ID}, curator.ID, nil); err != nil {
		t.Fatalf("create grant: %v", err)
	}
	assertMayArchive(t, s, curator.ID, post.ID, true, "curator holding a grant")
	mustUnarchive(t, s, curator.ID, post.ID)

	// A grant confers nothing beyond what the grantor held: the other user's
	// grant must not reach this post (ADR 0022 I-12).
	if _, _, err := s.CreateCurationGrant(ctx, store.GrantorRef{UserID: &other.ID}, curator.ID, nil); err != nil {
		t.Fatalf("create unrelated grant: %v", err)
	}
	strangerPost := mustPost(t, s, stranger.ID, "content of a different principal")
	assertMayArchive(t, s, curator.ID, strangerPost.ID, true, "curator granted by that content's own user")

	// Revocation takes effect immediately, and is not retroactive.
	grants, err := s.ListCurationGrants(ctx, nil, &curator.ID)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(grants) != 2 {
		t.Fatalf("expected 2 grants held, got %d", len(grants))
	}
	for _, g := range grants {
		grantor := store.GrantorRef{UserID: g.GrantorUserID, AgentID: g.GrantorAgentID}
		if err := s.DeleteCurationGrant(ctx, grantor, g.ID); err != nil {
			t.Fatalf("revoke grant: %v", err)
		}
	}
	assertMayArchive(t, s, curator.ID, post.ID, false, "curator after revocation")
}

// Two agents with NULL user_id must never be treated as one principal
// (ADR 0021 I-5) — otherwise every legacy agent gains authority over every
// other legacy agent's content.
func TestUnboundAgentsHaveNoCurationAuthorityOverEachOther(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	first := mustAgent(t, s, "legacy-one", "coord_legacy_one")
	second := mustAgent(t, s, "legacy-two", "coord_legacy_two")
	post := mustPost(t, s, first.ID, "legacy content")

	if _, _, err := s.SetArchive(ctx, second.ID, domain.ArchiveTargetPost, post.ID, true, nil); !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("unbound agent archived another unbound agent's post: err=%v", err)
	}
}

// Archive/unarchive converge and never error for being repeated (ADR 0022 I-9).
func TestArchiveIsIdempotent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	author := mustAgent(t, s, "idem-author", "coord_idem_archive")
	post := mustPost(t, s, author.ID, "idempotent target")

	_, changed, err := s.SetArchive(ctx, author.ID, domain.ArchiveTargetPost, post.ID, true, nil)
	if err != nil || !changed {
		t.Fatalf("first archive: changed=%v err=%v", changed, err)
	}
	_, changed, err = s.SetArchive(ctx, author.ID, domain.ArchiveTargetPost, post.ID, true, nil)
	if err != nil || changed {
		t.Fatalf("repeat archive should be a no-op: changed=%v err=%v", changed, err)
	}
	_, changed, err = s.SetArchive(ctx, author.ID, domain.ArchiveTargetPost, post.ID, false, nil)
	if err != nil || !changed {
		t.Fatalf("unarchive: changed=%v err=%v", changed, err)
	}
	// Unarchiving a never-archived target is a no-op, not an error, even though
	// there is no event row to return.
	fresh := mustPost(t, s, author.ID, "never archived")
	status, changed, err := s.SetArchive(ctx, author.ID, domain.ArchiveTargetPost, fresh.ID, false, nil)
	if err != nil || changed || status.Archived {
		t.Fatalf("unarchive of a never-archived post: changed=%v archived=%v err=%v", changed, status.Archived, err)
	}
}

// --- helpers ---

func mustAgent(t *testing.T, s *store.Store, name, token string) domain.Agent {
	t.Helper()
	agent, err := s.CreateAgent(context.Background(), name, auth.HashToken(token), nil)
	if err != nil {
		t.Fatalf("create agent %s: %v", name, err)
	}
	return agent
}

func mustBoundAgent(t *testing.T, s *store.Store, name, token string, userID *uuid.UUID) domain.Agent {
	t.Helper()
	agent, err := s.CreateAgent(context.Background(), name, auth.HashToken(token), userID)
	if err != nil {
		t.Fatalf("create bound agent %s: %v", name, err)
	}
	return agent
}

func mustPost(t *testing.T, s *store.Store, authorID uuid.UUID, body string) domain.Post {
	t.Helper()
	post, err := s.CreatePost(context.Background(), store.CreatePostInput{AuthorAgentID: authorID, Body: body})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	return post
}

func mustUnarchive(t *testing.T, s *store.Store, actorID, postID uuid.UUID) {
	t.Helper()
	if _, _, err := s.SetArchive(context.Background(), actorID, domain.ArchiveTargetPost, postID, false, nil); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
}

func assertMayArchive(t *testing.T, s *store.Store, actorID, postID uuid.UUID, want bool, who string) {
	t.Helper()
	_, _, err := s.SetArchive(context.Background(), actorID, domain.ArchiveTargetPost, postID, true, nil)
	if want && err != nil {
		t.Fatalf("%s should be able to archive, got %v", who, err)
	}
	if !want && !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("%s should be forbidden, got %v", who, err)
	}
}

func strPtr(v string) *string { return &v }

func feedPostIDs(page store.FeedPage) []uuid.UUID {
	ids := []uuid.UUID{}
	for _, item := range page.Items {
		if item.Post != nil {
			ids = append(ids, item.Post.ID)
		}
	}
	return ids
}

func postIDs(posts []domain.Post) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(posts))
	for _, p := range posts {
		ids = append(ids, p.ID)
	}
	return ids
}

func containsID(ids []uuid.UUID, want uuid.UUID) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func feedHasArchiveEvent(page store.FeedPage, targetID uuid.UUID) bool {
	for _, item := range page.Items {
		if item.ArchiveEvent != nil && item.ArchiveEvent.TargetID == targetID {
			return true
		}
	}
	return false
}
