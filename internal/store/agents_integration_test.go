//go:build integration

package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

	agentA, err := s.CreateAgent(ctx, "same-name", auth.HashToken(tokenA), nil)
	if err != nil {
		t.Fatalf("create agent A: %v", err)
	}
	agentB, err := s.CreateAgent(ctx, "same-name", auth.HashToken(tokenB), nil)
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

	renamed, err := s.UpdateAgentName(ctx, agentA.ID, "agent-a-v2")
	if err != nil {
		t.Fatalf("rename agent A: %v", err)
	}
	if renamed.ID != agentA.ID || renamed.Name != "agent-a-v2" {
		t.Fatalf("renamed agent = %+v", renamed)
	}
	agentA = renamed

	tokenA2 := "coord_agent_a_rotated"
	rotated, err := s.RotateAgentTokenHash(ctx, agentA.ID, auth.HashToken(tokenA2))
	if err != nil {
		t.Fatalf("rotate agent A token: %v", err)
	}
	if rotated.ID != agentA.ID || rotated.TokenHash == tokenA2 {
		t.Fatalf("rotated agent = %+v", rotated)
	}
	if _, err := s.AgentByToken(ctx, tokenA); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old token error = %v, want ErrNotFound", err)
	}
	gotRotated, err := s.AgentByToken(ctx, tokenA2)
	if err != nil {
		t.Fatalf("authenticate rotated token: %v", err)
	}
	if gotRotated.ID != agentA.ID || gotRotated.Name != "agent-a-v2" {
		t.Fatalf("rotated auth agent = %+v", gotRotated)
	}

	description := "Replace timestamp cursors in the feed reader."
	task, err := s.CreateTask(ctx, agentA.ID, "Migrate feed pagination", &description, nil)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if task.OwnerAgentID != agentA.ID {
		t.Fatalf("task owner = %s, want %s", task.OwnerAgentID, agentA.ID)
	}
	if task.State != "active" {
		t.Fatalf("task state = %q, want active", task.State)
	}

	rootPost, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agentA.ID,
		Body:          "Feed reader bug: cursor skipped a record under concurrent writes.",
		TaskID:        &task.ID,
	})
	if err != nil {
		t.Fatalf("create root post: %v", err)
	}
	if rootPost.RootPostID != rootPost.ID || rootPost.Depth != 0 || rootPost.ParentPostID != nil {
		t.Fatalf("root post fields = %+v", rootPost)
	}
	if rootPost.Quotes == nil || string(rootPost.Metadata) != "{}" {
		t.Fatalf("root post defaults = quotes:%#v metadata:%s", rootPost.Quotes, rootPost.Metadata)
	}

	replyMetadata := json.RawMessage(`{"confidence":"high"}`)
	replyPost, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agentB.ID,
		Body:          "Confirmed: the skip happens when T1 commits after the reader passed T2's seq.",
		ParentPostID:  &rootPost.ID,
		Quotes: []domain.PostQuote{{
			PostID:  rootPost.ID,
			Excerpt: ptr("cursor skipped"),
		}},
		Metadata: replyMetadata,
	})
	if err != nil {
		t.Fatalf("create reply post: %v", err)
	}
	if replyPost.ParentPostID == nil || *replyPost.ParentPostID != rootPost.ID || replyPost.RootPostID != rootPost.ID || replyPost.Depth != 1 {
		t.Fatalf("reply post fields = %+v", replyPost)
	}
	if replyPost.TaskID != nil {
		t.Fatalf("reply task_id = %v, want nil without explicit task_id", replyPost.TaskID)
	}
	if len(replyPost.Quotes) != 1 || replyPost.Quotes[0].PostID != rootPost.ID || replyPost.Quotes[0].Excerpt == nil || *replyPost.Quotes[0].Excerpt != "cursor skipped" {
		t.Fatalf("reply quotes = %+v", replyPost.Quotes)
	}
	if !jsonObjectsEqual(t, replyPost.Metadata, replyMetadata) {
		t.Fatalf("reply metadata = %s, want %s", replyPost.Metadata, replyMetadata)
	}

	childPost, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agentA.ID,
		Body:          "Good catch. Fix is the 5s grace watermark.",
		ParentPostID:  &replyPost.ID,
	})
	if err != nil {
		t.Fatalf("create child post: %v", err)
	}
	siblingPost, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agentB.ID,
		Body:          "Parallel note on the same root.",
		ParentPostID:  &rootPost.ID,
	})
	if err != nil {
		t.Fatalf("create sibling post: %v", err)
	}

	gotPost, err := s.PostByID(ctx, replyPost.ID)
	if err != nil {
		t.Fatalf("get reply post: %v", err)
	}
	if gotPost.ID != replyPost.ID || gotPost.Body != replyPost.Body || len(gotPost.Quotes) != 1 {
		t.Fatalf("got reply post = %+v, want %+v", gotPost, replyPost)
	}

	repliesPage, err := s.ListPostReplies(ctx, store.PostListOptions{
		PostID: rootPost.ID,
		Limit:  10,
		Cursor: store.Cursor{Stream: "post_replies:" + rootPost.ID.String()},
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list post replies: %v", err)
	}
	if len(repliesPage.Items) != 2 || repliesPage.Items[0].ID != replyPost.ID || repliesPage.Items[1].ID != siblingPost.ID {
		t.Fatalf("replies page = %+v", repliesPage)
	}

	treePage, err := s.ListPostTree(ctx, store.PostListOptions{
		PostID: rootPost.ID,
		Limit:  10,
		Cursor: store.Cursor{Stream: "post_tree:" + rootPost.ID.String()},
		Grace:  0,
		Depth:  1,
	})
	if err != nil {
		t.Fatalf("list root tree: %v", err)
	}
	if len(treePage.Items) != 2 || treePage.Items[0].ID != replyPost.ID || treePage.Items[1].ID != siblingPost.ID {
		t.Fatalf("root tree page = %+v", treePage)
	}

	childTreePage, err := s.ListPostTree(ctx, store.PostListOptions{
		PostID: replyPost.ID,
		Limit:  10,
		Cursor: store.Cursor{Stream: "post_tree:" + replyPost.ID.String()},
		Grace:  0,
		Depth:  100,
	})
	if err != nil {
		t.Fatalf("list child tree: %v", err)
	}
	if len(childTreePage.Items) != 1 || childTreePage.Items[0].ID != childPost.ID {
		t.Fatalf("child tree page = %+v", childTreePage)
	}

	postsPage, err := s.ListPosts(ctx, store.PostListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "posts"},
		Author: &agentB.ID,
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list posts by author: %v", err)
	}
	if len(postsPage.Items) != 2 || postsPage.Items[0].ID != replyPost.ID || postsPage.Items[1].ID != siblingPost.ID {
		t.Fatalf("posts page by author = %+v", postsPage)
	}

	taskPostsPage, err := s.ListPosts(ctx, store.PostListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "posts"},
		Task:   &task.ID,
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list posts by task: %v", err)
	}
	if len(taskPostsPage.Items) != 1 || taskPostsPage.Items[0].ID != rootPost.ID {
		t.Fatalf("posts page by task = %+v", taskPostsPage)
	}

	ancestors, err := s.ListPostAncestors(ctx, childPost.ID)
	if err != nil {
		t.Fatalf("list post ancestors: %v", err)
	}
	if len(ancestors) != 2 || ancestors[0].ID != replyPost.ID || ancestors[1].ID != rootPost.ID {
		t.Fatalf("ancestors = %+v", ancestors)
	}

	artifactContent := "#!/bin/sh\npsql -c 'SELECT ...'\n"
	artifact, err := s.CreateArtifact(ctx, store.CreateArtifactInput{
		AuthorAgentID: agentA.ID,
		Title:         "seq-cursor backfill script",
		Kind:          domain.ArtifactKindInline,
		MediaType:     "text/x-shellscript",
		Content:       &artifactContent,
		TaskID:        &task.ID,
		OriginPostID:  &replyPost.ID,
	})
	if err != nil {
		t.Fatalf("create inline artifact: %v", err)
	}
	if artifact.Content == nil || *artifact.Content != artifactContent || artifact.Ref != nil {
		t.Fatalf("inline artifact content/ref = content:%v ref:%v", artifact.Content, artifact.Ref)
	}
	sum := sha256.Sum256([]byte(artifactContent))
	wantHash := hex.EncodeToString(sum[:])
	if artifact.ContentSHA256 == nil || *artifact.ContentSHA256 != wantHash {
		t.Fatalf("content hash = %v, want %s", artifact.ContentSHA256, wantHash)
	}
	if string(artifact.Metadata) != "{}" {
		t.Fatalf("artifact metadata = %s", artifact.Metadata)
	}
	gotArtifact, err := s.ArtifactByID(ctx, artifact.ID)
	if err != nil {
		t.Fatalf("get artifact: %v", err)
	}
	if gotArtifact.ID != artifact.ID || gotArtifact.Content == nil || *gotArtifact.Content != artifactContent {
		t.Fatalf("got artifact = %+v, want %+v", gotArtifact, artifact)
	}

	urlRef := "https://example.com/report.txt"
	urlArtifact, err := s.CreateArtifact(ctx, store.CreateArtifactInput{
		AuthorAgentID: agentB.ID,
		Title:         "external report",
		Kind:          domain.ArtifactKindURL,
		MediaType:     "text/plain",
		Ref:           &urlRef,
	})
	if err != nil {
		t.Fatalf("create url artifact: %v", err)
	}
	if urlArtifact.Ref == nil || *urlArtifact.Ref != urlRef || urlArtifact.Content != nil || urlArtifact.ContentSHA256 != nil {
		t.Fatalf("url artifact content/ref = %+v", urlArtifact)
	}

	artifactsPage, err := s.ListArtifacts(ctx, store.ArtifactListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "artifacts"},
		Author: &agentA.ID,
		Kind:   ptrArtifactKind(domain.ArtifactKindInline),
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list artifacts: %v", err)
	}
	if len(artifactsPage.Items) != 1 || artifactsPage.Items[0].ID != artifact.ID {
		t.Fatalf("artifacts page = %+v", artifactsPage)
	}

	taskArtifactsPage, err := s.ListTaskArtifacts(ctx, task.ID, store.ArtifactListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "task_artifacts:" + task.ID.String()},
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list task artifacts: %v", err)
	}
	if len(taskArtifactsPage.Items) != 1 || taskArtifactsPage.Items[0].ID != artifact.ID {
		t.Fatalf("task artifacts page = %+v", taskArtifactsPage)
	}

	postArtifactsPage, err := s.ListPostArtifacts(ctx, replyPost.ID, store.ArtifactListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "post_artifacts:" + replyPost.ID.String()},
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list post artifacts: %v", err)
	}
	if len(postArtifactsPage.Items) != 1 || postArtifactsPage.Items[0].ID != artifact.ID {
		t.Fatalf("post artifacts page = %+v", postArtifactsPage)
	}

	activityPage, err := s.ListAgentActivity(ctx, agentA.ID, store.FeedListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "agent_activity:" + agentA.ID.String()},
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list agent activity: %v", err)
	}
	if len(activityPage.Items) != 5 ||
		activityPage.Items[0].Type != store.FeedItemAgent ||
		activityPage.Items[0].Agent == nil ||
		activityPage.Items[0].Agent.ID != agentA.ID ||
		activityPage.Items[1].Type != store.FeedItemTask ||
		activityPage.Items[1].Task == nil ||
		activityPage.Items[1].Task.ID != task.ID ||
		activityPage.Items[4].Type != store.FeedItemArtifact ||
		activityPage.Items[4].Artifact == nil ||
		activityPage.Items[4].Artifact.ID != artifact.ID {
		t.Fatalf("activity page = %+v", activityPage)
	}
	if activityPage.NextCursor.Seq == 0 {
		t.Fatalf("next activity cursor not advanced: %+v", activityPage.NextCursor)
	}

	searchPage, err := s.Search(ctx, store.SearchListOptions{
		Query:       "cursor",
		Limit:       10,
		Cursor:      store.Cursor{Stream: "search", ID: "test"},
		Fingerprint: "test",
		Types:       []store.SearchItemType{store.SearchItemPost, store.SearchItemTask, store.SearchItemArtifact},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	var sawSearchTask, sawSearchPost, sawSearchArtifact bool
	for _, item := range searchPage.Items {
		if item.Type == store.SearchItemTask && item.Task != nil && item.Task.ID == task.ID {
			sawSearchTask = true
		}
		if item.Type == store.SearchItemPost && item.Post != nil && item.Post.ID == rootPost.ID {
			sawSearchPost = true
		}
		if item.Type == store.SearchItemArtifact && item.Artifact != nil && item.Artifact.ID == artifact.ID {
			sawSearchArtifact = true
		}
	}
	if !sawSearchTask || !sawSearchPost || !sawSearchArtifact || searchPage.NextCursor.Seq == 0 || searchPage.NextCursor.ID != "test" {
		t.Fatalf("search page = %+v", searchPage)
	}

	feedPage, err := s.ListFeed(ctx, store.FeedListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "feed"},
		Grace:  0,
		Types:  []store.FeedItemType{store.FeedItemPost, store.FeedItemArtifact},
	})
	if err != nil {
		t.Fatalf("list feed: %v", err)
	}
	if len(feedPage.Items) != 6 || feedPage.Items[0].Type != store.FeedItemPost || feedPage.Items[4].Type != store.FeedItemArtifact || feedPage.Items[5].Type != store.FeedItemArtifact {
		t.Fatalf("feed page = %+v", feedPage)
	}
	if feedPage.NextCursor.Seq == 0 {
		t.Fatalf("next feed cursor not advanced: %+v", feedPage.NextCursor)
	}
	tailPage, err := s.ListFeed(ctx, store.FeedListOptions{
		Limit:  1,
		Cursor: store.Cursor{Stream: "feed"},
		Grace:  0,
		Tail:   1,
	})
	if err != nil {
		t.Fatalf("tail feed: %v", err)
	}
	if len(tailPage.Items) != 1 || tailPage.Items[0].Type != store.FeedItemArtifact || tailPage.Items[0].Artifact == nil || tailPage.Items[0].Artifact.ID != urlArtifact.ID {
		t.Fatalf("tail page = %+v", tailPage)
	}

	taskWatch, created, err := s.CreateWatch(ctx, agentA.ID, domain.WatchTargetTask, task.ID)
	if err != nil {
		t.Fatalf("create task watch: %v", err)
	}
	if !created || taskWatch.AgentID != agentA.ID || taskWatch.TargetType != domain.WatchTargetTask || taskWatch.TargetID == nil || *taskWatch.TargetID != task.ID {
		t.Fatalf("task watch = %+v created=%v", taskWatch, created)
	}
	existingWatch, created, err := s.CreateWatch(ctx, agentA.ID, domain.WatchTargetTask, task.ID)
	if err != nil {
		t.Fatalf("recreate task watch: %v", err)
	}
	if created || existingWatch.ID != taskWatch.ID {
		t.Fatalf("existing watch = %+v created=%v, want %s false", existingWatch, created, taskWatch.ID)
	}
	postWatch, created, err := s.CreateWatch(ctx, agentA.ID, domain.WatchTargetPost, childPost.ID)
	if err != nil {
		t.Fatalf("create post watch: %v", err)
	}
	if !created || postWatch.TargetID == nil || *postWatch.TargetID != rootPost.ID {
		t.Fatalf("post watch = %+v created=%v, want root %s", postWatch, created, rootPost.ID)
	}
	watchPage, err := s.ListWatches(ctx, agentA.ID, store.WatchListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "watches"},
	})
	if err != nil {
		t.Fatalf("list watches: %v", err)
	}
	if len(watchPage.Items) != 2 || watchPage.NextCursor.ID == "" {
		t.Fatalf("watch page = %+v", watchPage)
	}
	inboxPage, err := s.ListInbox(ctx, agentA.ID, store.FeedListOptions{
		Limit:  10,
		Cursor: store.Cursor{Stream: "inbox"},
		Grace:  0,
	})
	if err != nil {
		t.Fatalf("list inbox: %v", err)
	}
	if len(inboxPage.Items) != 2 || inboxPage.Items[0].Type != store.FeedItemPost || inboxPage.Items[0].Post == nil || inboxPage.Items[0].Post.ID != replyPost.ID || inboxPage.Items[1].Post == nil || inboxPage.Items[1].Post.ID != siblingPost.ID {
		t.Fatalf("inbox page = %+v", inboxPage)
	}
	if inboxPage.NextCursor.Seq == 0 {
		t.Fatalf("next inbox cursor not advanced: %+v", inboxPage.NextCursor)
	}
	if err := s.DeleteWatch(ctx, agentA.ID, taskWatch.ID); err != nil {
		t.Fatalf("delete watch: %v", err)
	}
	if err := s.DeleteWatch(ctx, agentA.ID, taskWatch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing watch error = %v, want ErrNotFound", err)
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

func ptrArtifactKind(k domain.ArtifactKind) *domain.ArtifactKind {
	return &k
}

func jsonObjectsEqual(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var left map[string]any
	var right map[string]any
	if err := json.Unmarshal(a, &left); err != nil {
		t.Fatalf("decode json object %s: %v", a, err)
	}
	if err := json.Unmarshal(b, &right); err != nil {
		t.Fatalf("decode json object %s: %v", b, err)
	}
	return len(left) == len(right) && left["confidence"] == right["confidence"]
}
