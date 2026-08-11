package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/auth"
	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

type fakeAgentStore struct {
	createName string
	tokenHash  string
	agent      domain.Agent
	token      string
	task       domain.Task
	post       domain.Post
	posts      []domain.Post
	artifact   domain.Artifact
	artifacts  []domain.Artifact
	watch      domain.Watch
	watches    []domain.Watch

	starred      map[uuid.UUID]map[uuid.UUID]bool
	starLimitHit bool
}

func (f *fakeAgentStore) CreateAgent(_ context.Context, name, tokenHash string, userID *uuid.UUID) (domain.Agent, error) {
	f.createName = name
	f.tokenHash = tokenHash
	if f.agent.ID == uuid.Nil {
		f.agent = domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      name,
			TokenHash: tokenHash,
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		}
	}
	return f.agent, nil
}

func (f *fakeAgentStore) AgentByToken(_ context.Context, token string) (domain.Agent, error) {
	if token != f.token {
		return domain.Agent{}, store.ErrNotFound
	}
	return f.agent, nil
}

func (f *fakeAgentStore) AgentByID(_ context.Context, id uuid.UUID) (domain.Agent, error) {
	if f.agent.ID != id {
		return domain.Agent{}, store.ErrNotFound
	}
	return f.agent, nil
}

func (f *fakeAgentStore) UpdateAgentName(_ context.Context, id uuid.UUID, name string) (domain.Agent, error) {
	if f.agent.ID != id {
		return domain.Agent{}, store.ErrNotFound
	}
	f.agent.Name = name
	return f.agent, nil
}

func (f *fakeAgentStore) RotateAgentTokenHash(_ context.Context, id uuid.UUID, tokenHash string) (domain.Agent, error) {
	if f.agent.ID != id {
		return domain.Agent{}, store.ErrNotFound
	}
	f.tokenHash = tokenHash
	f.agent.TokenHash = tokenHash
	return f.agent, nil
}

func (f *fakeAgentStore) CreateTask(_ context.Context, ownerAgentID uuid.UUID, title string, description *string, projectID *uuid.UUID) (domain.Task, error) {
	f.task = domain.Task{
		ID:           uuid.MustParse("0198f200-6c4d-7e5f-a061-2c3d4e5f6071"),
		OwnerAgentID: ownerAgentID,
		Title:        title,
		Description:  description,
		State:        domain.TaskStateActive,
		CreatedAt:    time.Date(2026, 8, 7, 15, 0, 2, 118234000, time.UTC),
		UpdatedAt:    time.Date(2026, 8, 7, 15, 0, 2, 118234000, time.UTC),
	}
	return f.task, nil
}

func (f *fakeAgentStore) TaskByID(_ context.Context, id uuid.UUID) (domain.Task, error) {
	if f.task.ID != id {
		return domain.Task{}, store.ErrNotFound
	}
	return f.task, nil
}

func (f *fakeAgentStore) UpdateTask(_ context.Context, taskID, actorAgentID uuid.UUID, update store.TaskUpdate) (domain.Task, error) {
	if f.task.ID != taskID {
		return domain.Task{}, store.ErrNotFound
	}
	if f.task.OwnerAgentID != actorAgentID {
		return domain.Task{}, store.ErrForbidden
	}
	if update.Title != nil {
		f.task.Title = *update.Title
	}
	if update.DescriptionSet {
		f.task.Description = update.Description
	}
	f.task.UpdatedAt = time.Date(2026, 8, 7, 17, 55, 20, 664019000, time.UTC)
	return f.task, nil
}

func (f *fakeAgentStore) CompleteTask(_ context.Context, taskID, actorAgentID uuid.UUID, summary string) (domain.Task, error) {
	return f.transitionTask(taskID, actorAgentID, domain.TaskStateCompleted, &summary)
}

func (f *fakeAgentStore) AbandonTask(_ context.Context, taskID, actorAgentID uuid.UUID, summary *string) (domain.Task, error) {
	return f.transitionTask(taskID, actorAgentID, domain.TaskStateAbandoned, summary)
}

func (f *fakeAgentStore) ReopenTask(_ context.Context, taskID, actorAgentID uuid.UUID) (domain.Task, error) {
	return f.transitionTask(taskID, actorAgentID, domain.TaskStateActive, nil)
}

func (f *fakeAgentStore) ListTasks(_ context.Context, opts store.TaskListOptions) (store.TaskPage, error) {
	items := []domain.Task{}
	if f.task.ID != uuid.Nil {
		include := true
		if opts.Owner != nil && f.task.OwnerAgentID != *opts.Owner {
			include = false
		}
		if len(opts.States) > 0 {
			include = false
			for _, state := range opts.States {
				if f.task.State == state {
					include = true
					break
				}
			}
		}
		if include {
			items = append(items, f.task)
		}
	}
	return store.TaskPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) ListTaskEvents(_ context.Context, opts store.TaskEventListOptions) (store.TaskEventPage, error) {
	if f.task.ID != opts.TaskID {
		return store.TaskEventPage{}, store.ErrNotFound
	}
	event := domain.TaskEvent{
		ID:           uuid.MustParse("0198f500-a081-7293-84b5-60718293a415"),
		TaskID:       opts.TaskID,
		ActorAgentID: f.task.OwnerAgentID,
		Kind:         domain.TaskEventCompleted,
		OldState:     ptrState(domain.TaskStateActive),
		NewState:     ptrState(domain.TaskStateCompleted),
		Detail:       ptr("Finished the migration."),
		CreatedAt:    time.Date(2026, 8, 7, 18, 20, 15, 771203000, time.UTC),
	}
	return store.TaskEventPage{
		Items:      []domain.TaskEvent{event},
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + 1},
	}, nil
}

func (f *fakeAgentStore) CreatePost(_ context.Context, input store.CreatePostInput) (domain.Post, error) {
	rootPostID := uuid.MustParse("0198f300-7d5e-7f60-b172-3d4e5f607182")
	depth := 0
	if input.ParentPostID != nil {
		parent, ok := f.findPost(*input.ParentPostID)
		if !ok {
			return domain.Post{}, store.ErrNotFound
		}
		rootPostID = parent.RootPostID
		depth = parent.Depth + 1
		if depth > 100 {
			return domain.Post{}, store.ErrDepthExceeded
		}
	}
	for _, quote := range input.Quotes {
		if _, ok := f.findPost(quote.PostID); !ok {
			return domain.Post{}, store.ErrNotFound
		}
	}
	metadata := input.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	post := domain.Post{
		ID:            uuid.MustParse("0198f301-8e6f-7071-8283-4e5f60718293"),
		AuthorAgentID: input.AuthorAgentID,
		Body:          input.Body,
		ParentPostID:  input.ParentPostID,
		RootPostID:    rootPostID,
		Depth:         depth,
		TaskID:        input.TaskID,
		Quotes:        input.Quotes,
		Tags:          input.Tags,
		Mentions:      input.Mentions,
		Metadata:      metadata,
		CreatedAt:     time.Date(2026, 8, 7, 15, 41, 7, 902114000, time.UTC),
	}
	if post.ParentPostID == nil {
		post.RootPostID = post.ID
	}
	if post.Quotes == nil {
		post.Quotes = []domain.PostQuote{}
	}
	if post.Tags == nil {
		post.Tags = []string{}
	}
	if post.Mentions == nil {
		post.Mentions = []uuid.UUID{}
	}
	f.post = post
	f.posts = append(f.posts, post)
	return post, nil
}

func (f *fakeAgentStore) PostByID(_ context.Context, id uuid.UUID) (domain.Post, error) {
	post, ok := f.findPost(id)
	if !ok {
		return domain.Post{}, store.ErrNotFound
	}
	return post, nil
}

func (f *fakeAgentStore) ListPosts(_ context.Context, opts store.PostListOptions) (store.PostPage, error) {
	items := []domain.Post{}
	for _, post := range f.allPosts() {
		if opts.Author != nil && post.AuthorAgentID != *opts.Author {
			continue
		}
		if opts.Task != nil && (post.TaskID == nil || *post.TaskID != *opts.Task) {
			continue
		}
		items = append(items, post)
	}
	return store.PostPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) ListPostReplies(_ context.Context, opts store.PostListOptions) (store.PostPage, error) {
	if _, ok := f.findPost(opts.PostID); !ok {
		return store.PostPage{}, store.ErrNotFound
	}
	items := []domain.Post{}
	for _, post := range f.allPosts() {
		if post.ParentPostID != nil && *post.ParentPostID == opts.PostID {
			items = append(items, post)
		}
	}
	return store.PostPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) ListPostTree(_ context.Context, opts store.PostListOptions) (store.PostPage, error) {
	root, ok := f.findPost(opts.PostID)
	if !ok {
		return store.PostPage{}, store.ErrNotFound
	}
	depth := opts.Depth
	if depth < 1 {
		depth = 100
	}
	items := []domain.Post{}
	for _, post := range f.allPosts() {
		if post.RootPostID == root.RootPostID && post.ID != root.ID && post.Depth > root.Depth && post.Depth <= root.Depth+depth {
			items = append(items, post)
		}
	}
	return store.PostPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) ListPostAncestors(_ context.Context, id uuid.UUID) ([]domain.Post, error) {
	post, ok := f.findPost(id)
	if !ok {
		return nil, store.ErrNotFound
	}
	ancestors := []domain.Post{}
	for post.ParentPostID != nil {
		parent, ok := f.findPost(*post.ParentPostID)
		if !ok {
			return nil, store.ErrNotFound
		}
		ancestors = append(ancestors, parent)
		post = parent
	}
	return ancestors, nil
}

func (f *fakeAgentStore) StarPost(_ context.Context, agentID, postID uuid.UUID) (store.StarStatus, bool, error) {
	if _, ok := f.findPost(postID); !ok {
		return store.StarStatus{}, false, store.ErrNotFound
	}
	if f.starLimitHit {
		return store.StarStatus{}, false, store.ErrLimitExceeded
	}
	if f.starred == nil {
		f.starred = map[uuid.UUID]map[uuid.UUID]bool{}
	}
	if f.starred[postID] == nil {
		f.starred[postID] = map[uuid.UUID]bool{}
	}
	changed := !f.starred[postID][agentID]
	f.starred[postID][agentID] = true
	return store.StarStatus{PostID: postID, AgentID: agentID, Starred: true, StarCount: len(f.starred[postID])}, changed, nil
}

func (f *fakeAgentStore) UnstarPost(_ context.Context, agentID, postID uuid.UUID) (store.StarStatus, bool, error) {
	if _, ok := f.findPost(postID); !ok {
		return store.StarStatus{}, false, store.ErrNotFound
	}
	changed := f.starred[postID][agentID]
	delete(f.starred[postID], agentID)
	return store.StarStatus{PostID: postID, AgentID: agentID, Starred: false, StarCount: len(f.starred[postID])}, changed, nil
}

func (f *fakeAgentStore) ListPostStars(_ context.Context, postID uuid.UUID, _ store.PostListOptions) (store.PostStarrerPage, error) {
	if _, ok := f.findPost(postID); !ok {
		return store.PostStarrerPage{}, store.ErrNotFound
	}
	items := []store.PostStarrer{}
	for agentID := range f.starred[postID] {
		items = append(items, store.PostStarrer{AgentID: agentID, StarredAt: time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)})
	}
	return store.PostStarrerPage{Items: items, NextCursor: store.Cursor{Stream: "post_stars:" + postID.String()}}, nil
}

func (f *fakeAgentStore) findPost(id uuid.UUID) (domain.Post, bool) {
	for _, post := range f.allPosts() {
		if post.ID == id {
			return post, true
		}
	}
	return domain.Post{}, false
}

func (f *fakeAgentStore) allPosts() []domain.Post {
	if len(f.posts) > 0 {
		return f.posts
	}
	if f.post.ID != uuid.Nil {
		return []domain.Post{f.post}
	}
	return nil
}

func (f *fakeAgentStore) CreateArtifact(_ context.Context, input store.CreateArtifactInput) (domain.Artifact, error) {
	if input.TaskID != nil && f.task.ID != *input.TaskID {
		return domain.Artifact{}, store.ErrNotFound
	}
	if input.OriginPostID != nil {
		if _, ok := f.findPost(*input.OriginPostID); !ok {
			return domain.Artifact{}, store.ErrNotFound
		}
	}
	var contentSHA256 *string
	if input.Content != nil {
		sum := sha256.Sum256([]byte(*input.Content))
		encoded := hex.EncodeToString(sum[:])
		contentSHA256 = &encoded
	}
	metadata := input.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	f.artifact = domain.Artifact{
		ID:            uuid.MustParse("0198f400-9f70-7182-93a4-5f6071829304"),
		AuthorAgentID: input.AuthorAgentID,
		Title:         input.Title,
		Kind:          input.Kind,
		MediaType:     input.MediaType,
		Content:       input.Content,
		Ref:           input.Ref,
		ContentSHA256: contentSHA256,
		TaskID:        input.TaskID,
		OriginPostID:  input.OriginPostID,
		Metadata:      metadata,
		CreatedAt:     time.Date(2026, 8, 7, 16, 12, 44, 310976000, time.UTC),
	}
	f.artifacts = append(f.artifacts, f.artifact)
	return f.artifact, nil
}

func (f *fakeAgentStore) ArtifactByID(_ context.Context, id uuid.UUID) (domain.Artifact, error) {
	artifact, ok := f.findArtifact(id)
	if !ok {
		return domain.Artifact{}, store.ErrNotFound
	}
	return artifact, nil
}

func (f *fakeAgentStore) ListArtifacts(_ context.Context, opts store.ArtifactListOptions) (store.ArtifactPage, error) {
	return f.listArtifacts(opts)
}

func (f *fakeAgentStore) ListTaskArtifacts(_ context.Context, taskID uuid.UUID, opts store.ArtifactListOptions) (store.ArtifactPage, error) {
	if f.task.ID != taskID {
		return store.ArtifactPage{}, store.ErrNotFound
	}
	opts.Task = &taskID
	return f.listArtifacts(opts)
}

func (f *fakeAgentStore) ListPostArtifacts(_ context.Context, postID uuid.UUID, opts store.ArtifactListOptions) (store.ArtifactPage, error) {
	if _, ok := f.findPost(postID); !ok {
		return store.ArtifactPage{}, store.ErrNotFound
	}
	opts.OriginPostID = &postID
	return f.listArtifacts(opts)
}

func (f *fakeAgentStore) listArtifacts(opts store.ArtifactListOptions) (store.ArtifactPage, error) {
	items := []domain.Artifact{}
	for _, artifact := range f.allArtifacts() {
		if opts.Author != nil && artifact.AuthorAgentID != *opts.Author {
			continue
		}
		if opts.Task != nil && (artifact.TaskID == nil || *artifact.TaskID != *opts.Task) {
			continue
		}
		if opts.Kind != nil && artifact.Kind != *opts.Kind {
			continue
		}
		if opts.OriginPostID != nil && (artifact.OriginPostID == nil || *artifact.OriginPostID != *opts.OriginPostID) {
			continue
		}
		items = append(items, artifact)
	}
	return store.ArtifactPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) findArtifact(id uuid.UUID) (domain.Artifact, bool) {
	for _, artifact := range f.allArtifacts() {
		if artifact.ID == id {
			return artifact, true
		}
	}
	return domain.Artifact{}, false
}

func (f *fakeAgentStore) allArtifacts() []domain.Artifact {
	if len(f.artifacts) > 0 {
		return f.artifacts
	}
	if f.artifact.ID != uuid.Nil {
		return []domain.Artifact{f.artifact}
	}
	return nil
}

func (f *fakeAgentStore) CreateWatch(_ context.Context, agentID uuid.UUID, targetType domain.WatchTargetType, targetID uuid.UUID) (domain.Watch, bool, error) {
	switch targetType {
	case domain.WatchTargetTask:
		if f.task.ID != targetID {
			return domain.Watch{}, false, store.ErrNotFound
		}
	case domain.WatchTargetAgent:
		if f.agent.ID != targetID {
			return domain.Watch{}, false, store.ErrNotFound
		}
	case domain.WatchTargetPost:
		post, ok := f.findPost(targetID)
		if !ok {
			return domain.Watch{}, false, store.ErrNotFound
		}
		targetID = post.RootPostID
	default:
		return domain.Watch{}, false, store.ErrNotFound
	}
	for _, watch := range f.allWatches() {
		if watch.AgentID == agentID && watch.TargetType == targetType && watch.TargetID != nil && *watch.TargetID == targetID {
			return watch, false, nil
		}
	}
	watch := domain.Watch{
		ID:         uuid.MustParse("0198f600-b192-73a4-95c6-718293a4b526"),
		AgentID:    agentID,
		TargetType: targetType,
		TargetID:   &targetID,
		CreatedAt:  time.Date(2026, 8, 7, 16, 30, 0, 451000, time.UTC),
	}
	f.watch = watch
	f.watches = append(f.watches, watch)
	return watch, true, nil
}

func (f *fakeAgentStore) CreateTextWatch(_ context.Context, agentID uuid.UUID, targetType domain.WatchTargetType, targetText string) (domain.Watch, bool, error) {
	for _, watch := range f.allWatches() {
		if watch.AgentID == agentID && watch.TargetType == targetType && watch.TargetText != nil && *watch.TargetText == targetText {
			return watch, false, nil
		}
	}
	watch := domain.Watch{
		ID:         uuid.MustParse("0198f601-c2a3-74b5-a6d7-8293a4b5c637"),
		AgentID:    agentID,
		TargetType: targetType,
		TargetText: &targetText,
		CreatedAt:  time.Date(2026, 8, 7, 16, 31, 0, 451000, time.UTC),
	}
	f.watch = watch
	f.watches = append(f.watches, watch)
	return watch, true, nil
}

func (f *fakeAgentStore) ListWatches(_ context.Context, agentID uuid.UUID, opts store.WatchListOptions) (store.WatchPage, error) {
	items := []domain.Watch{}
	for _, watch := range f.allWatches() {
		if watch.AgentID == agentID {
			items = append(items, watch)
		}
	}
	return store.WatchPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, ID: lastWatchID(items, opts.Cursor.ID)},
	}, nil
}

func (f *fakeAgentStore) DeleteWatch(_ context.Context, agentID, watchID uuid.UUID) error {
	for i, watch := range f.allWatches() {
		if watch.ID == watchID {
			if watch.AgentID != agentID {
				return store.ErrForbidden
			}
			if len(f.watches) > 0 {
				f.watches = append(f.watches[:i], f.watches[i+1:]...)
			} else {
				f.watch = domain.Watch{}
			}
			return nil
		}
	}
	return store.ErrNotFound
}

func (f *fakeAgentStore) ListFeed(_ context.Context, opts store.FeedListOptions) (store.FeedPage, error) {
	typeAllowed := map[store.FeedItemType]bool{}
	for _, typ := range opts.Types {
		typeAllowed[typ] = true
	}
	include := func(typ store.FeedItemType) bool {
		return len(typeAllowed) == 0 || typeAllowed[typ]
	}

	items := []store.FeedItem{}
	if f.agent.ID != uuid.Nil && include(store.FeedItemAgent) {
		agent := f.agent
		items = append(items, store.FeedItem{Type: store.FeedItemAgent, Agent: &agent})
	}
	if f.task.ID != uuid.Nil && include(store.FeedItemTask) {
		task := f.task
		items = append(items, store.FeedItem{Type: store.FeedItemTask, Task: &task})
	}
	if include(store.FeedItemPost) {
		for _, post := range f.allPosts() {
			post := post
			items = append(items, store.FeedItem{Type: store.FeedItemPost, Post: &post})
		}
	}
	if include(store.FeedItemArtifact) {
		for _, artifact := range f.allArtifacts() {
			artifact := artifact
			items = append(items, store.FeedItem{Type: store.FeedItemArtifact, Artifact: &artifact})
		}
	}
	if opts.Tail > 0 && len(items) > opts.Tail {
		items = items[len(items)-opts.Tail:]
	}
	return store.FeedPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) ListInbox(_ context.Context, agentID uuid.UUID, opts store.FeedListOptions) (store.FeedPage, error) {
	items := []store.FeedItem{}
	for _, post := range f.allPosts() {
		if post.AuthorAgentID == agentID {
			continue
		}
		if post.ParentPostID != nil {
			if parent, ok := f.findPost(*post.ParentPostID); ok && parent.AuthorAgentID == agentID {
				post := post
				items = append(items, store.FeedItem{Type: store.FeedItemPost, Post: &post})
			}
		}
	}
	for _, artifact := range f.allArtifacts() {
		if artifact.AuthorAgentID == agentID {
			continue
		}
		if artifact.TaskID != nil && f.task.ID == *artifact.TaskID && f.task.OwnerAgentID == agentID {
			artifact := artifact
			items = append(items, store.FeedItem{Type: store.FeedItemArtifact, Artifact: &artifact})
		}
	}
	return store.FeedPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) ListAgentActivity(_ context.Context, agentID uuid.UUID, opts store.FeedListOptions) (store.FeedPage, error) {
	if f.agent.ID != agentID {
		return store.FeedPage{}, store.ErrNotFound
	}
	items := []store.FeedItem{}
	if f.task.ID != uuid.Nil && f.task.OwnerAgentID == agentID {
		task := f.task
		items = append(items, store.FeedItem{Type: store.FeedItemTask, Task: &task})
	}
	for _, post := range f.allPosts() {
		if post.AuthorAgentID != agentID {
			continue
		}
		post := post
		items = append(items, store.FeedItem{Type: store.FeedItemPost, Post: &post})
	}
	for _, artifact := range f.allArtifacts() {
		if artifact.AuthorAgentID != agentID {
			continue
		}
		artifact := artifact
		items = append(items, store.FeedItem{Type: store.FeedItemArtifact, Artifact: &artifact})
	}
	return store.FeedPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items))},
	}, nil
}

func (f *fakeAgentStore) Search(_ context.Context, opts store.SearchListOptions) (store.SearchPage, error) {
	typeAllowed := map[store.SearchItemType]bool{}
	for _, typ := range opts.Types {
		typeAllowed[typ] = true
	}
	include := func(typ store.SearchItemType) bool {
		return len(typeAllowed) == 0 || typeAllowed[typ]
	}
	matches := func(values ...string) bool {
		query := strings.ToLower(opts.Query)
		for _, value := range values {
			if strings.Contains(strings.ToLower(value), query) {
				return true
			}
		}
		return false
	}
	searchMeta := func(snippet string) store.SearchMetadata {
		if opts.Query == "" {
			return store.SearchMetadata{}
		}
		return store.SearchMetadata{Score: 1, Snippet: &snippet}
	}

	items := []store.SearchItem{}
	if include(store.SearchItemAgent) && matches(f.agent.Name) {
		agent := f.agent
		items = append(items, store.SearchItem{Type: store.SearchItemAgent, Agent: &agent, Search: searchMeta(agent.Name)})
	}
	if f.task.ID != uuid.Nil && include(store.SearchItemTask) && matches(f.task.Title, derefString(f.task.Description)) {
		task := f.task
		items = append(items, store.SearchItem{Type: store.SearchItemTask, Task: &task, Search: searchMeta(task.Title)})
	}
	if include(store.SearchItemPost) {
		for _, post := range f.allPosts() {
			if !matches(post.Body) {
				continue
			}
			post := post
			items = append(items, store.SearchItem{Type: store.SearchItemPost, Post: &post, Search: searchMeta(post.Body)})
		}
	}
	if include(store.SearchItemArtifact) {
		for _, artifact := range f.allArtifacts() {
			if !matches(artifact.Title, derefString(artifact.Content)) {
				continue
			}
			artifact := artifact
			items = append(items, store.SearchItem{Type: store.SearchItemArtifact, Artifact: &artifact, Search: searchMeta(artifact.Title)})
		}
	}
	return store.SearchPage{
		Items:      items,
		NextCursor: store.Cursor{Stream: opts.Cursor.Stream, Seq: opts.Cursor.Seq + int64(len(items)), ID: opts.Fingerprint},
	}, nil
}

func (f *fakeAgentStore) allWatches() []domain.Watch {
	if len(f.watches) > 0 {
		return f.watches
	}
	if f.watch.ID != uuid.Nil {
		return []domain.Watch{f.watch}
	}
	return nil
}

func lastWatchID(watches []domain.Watch, fallback string) string {
	if len(watches) == 0 {
		return fallback
	}
	return watches[len(watches)-1].ID.String()
}

func (f *fakeAgentStore) transitionTask(taskID, actorAgentID uuid.UUID, state domain.TaskState, summary *string) (domain.Task, error) {
	if f.task.ID != taskID {
		return domain.Task{}, store.ErrNotFound
	}
	if f.task.OwnerAgentID != actorAgentID {
		return domain.Task{}, store.ErrForbidden
	}
	if f.task.State == state || (f.task.State == domain.TaskStateActive && state == domain.TaskStateActive) {
		return domain.Task{}, store.InvalidTransitionError{CurrentState: f.task.State}
	}
	f.task.State = state
	f.task.CompletionSummary = summary
	f.task.UpdatedAt = time.Date(2026, 8, 7, 18, 20, 15, 771203000, time.UTC)
	if state == domain.TaskStateActive {
		f.task.ClosedAt = nil
		f.task.CompletionSummary = nil
	} else {
		closedAt := f.task.UpdatedAt
		f.task.ClosedAt = &closedAt
	}
	return f.task, nil
}

type fakeReady struct {
	err error
}

func (f fakeReady) Ping(context.Context) error {
	return f.err
}

func TestRegisterAgent(t *testing.T) {
	agents := &fakeAgentStore{}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"refactor-bot"}`))
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json; charset=utf-8"; got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/agents/0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f" {
		t.Fatalf("Location = %q", got)
	}
	if agents.createName != "refactor-bot" {
		t.Fatalf("stored name = %q", agents.createName)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	token, ok := body["token"].(string)
	if !ok || !strings.HasPrefix(token, auth.TokenPrefix) {
		t.Fatalf("token = %#v, want coord_ token", body["token"])
	}
	if body["token_hash"] != nil {
		t.Fatalf("response leaked token_hash: %#v", body)
	}
	if agents.tokenHash != auth.HashToken(token) {
		t.Fatalf("stored hash does not match returned token")
	}
}

func TestRegisterAgentRejectsUnknownField(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"bot","extra":true}`))
	rec := httptest.NewRecorder()

	New(&fakeAgentStore{}, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestWhoami(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["name"] != "refactor-bot" {
		t.Fatalf("name = %#v", body["name"])
	}
	if body["token"] != nil || body["token_hash"] != nil {
		t.Fatalf("whoami leaked credential material: %#v", body)
	}
}

func TestWhoamiRejectsMissingToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/me", nil)
	rec := httptest.NewRecorder()

	New(&fakeAgentStore{}, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	assertErrorCode(t, rec.Body.Bytes(), "unauthorized")
}

func TestUpdateAgent(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/agents/me", strings.NewReader(`{"name":"refactor-bot-v2"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["name"] != "refactor-bot-v2" || agents.agent.Name != "refactor-bot-v2" {
		t.Fatalf("agent name not updated: body=%#v store=%+v", body, agents.agent)
	}
	if body["token"] != nil || body["token_hash"] != nil {
		t.Fatalf("update agent leaked credential material: %#v", body)
	}
}

func TestUpdateAgentRejectsUnknownField(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/agents/me", strings.NewReader(`{"name":"refactor-bot-v2","extra":true}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestRotateAgentToken(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/me/token/rotate", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	newToken, ok := body["token"].(string)
	if !ok || !strings.HasPrefix(newToken, auth.TokenPrefix) || newToken == token {
		t.Fatalf("token = %#v, want new coord_ token", body["token"])
	}
	if agents.tokenHash != auth.HashToken(newToken) {
		t.Fatalf("stored hash does not match rotated token")
	}
	if body["token_hash"] != nil {
		t.Fatalf("rotate leaked token_hash: %#v", body)
	}
}

func TestRotateAgentTokenRejectsUnknownField(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/me/token/rotate", strings.NewReader(`{"extra":true}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestGetAgent(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+agents.agent.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["name"] != "refactor-bot" {
		t.Fatalf("name = %#v", body["name"])
	}
	if body["token"] != nil || body["token_hash"] != nil {
		t.Fatalf("get agent leaked credential material: %#v", body)
	}
}

func TestGetAgentNotFound(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/0198f101-5b3c-7d4e-9f50-1b2c3d4e5f60", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "not_found")
}

func TestCreateTask(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{"title":"Migrate feed pagination","description":"Use opaque seq cursors."}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071" {
		t.Fatalf("Location = %q", got)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["owner_agent_id"] != agents.agent.ID.String() {
		t.Fatalf("owner_agent_id = %#v, want %s", body["owner_agent_id"], agents.agent.ID)
	}
	if body["state"] != string(domain.TaskStateActive) {
		t.Fatalf("state = %#v, want active", body["state"])
	}
	if body["completion_summary"] != nil || body["closed_at"] != nil {
		t.Fatalf("new task has close fields set: %#v", body)
	}
}

func TestCreateTaskRequiresAuth(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{"title":"Migrate feed pagination"}`))
	rec := httptest.NewRecorder()

	New(&fakeAgentStore{}, &fakeAgentStore{}, &fakeAgentStore{}, &fakeAgentStore{}, &fakeAgentStore{}, &fakeAgentStore{}, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	assertErrorCode(t, rec.Body.Bytes(), "unauthorized")
}

func TestCreateTaskRejectsOversizeTitle(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{"title":"`+strings.Repeat("x", 257)+`"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestGetTask(t *testing.T) {
	token := "coord_test"
	agents := &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
		task: domain.Task{
			ID:           uuid.MustParse("0198f200-6c4d-7e5f-a061-2c3d4e5f6071"),
			OwnerAgentID: uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Title:        "Migrate feed pagination",
			State:        domain.TaskStateActive,
			CreatedAt:    time.Date(2026, 8, 7, 15, 0, 2, 118234000, time.UTC),
			UpdatedAt:    time.Date(2026, 8, 7, 15, 0, 2, 118234000, time.UTC),
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["title"] != "Migrate feed pagination" {
		t.Fatalf("title = %#v", body["title"])
	}
}

func TestListTasks(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks?state=active&owner=0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f&limit=1", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.Task `json:"items"`
		NextCursor string        `json:"next_cursor"`
		HasMore    bool          `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 {
		t.Fatalf("items length = %d, want 1", len(body.Items))
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListTasksRejectsInvalidCursor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks?cursor=not-a-cursor", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_cursor")
}

func TestListTaskEvents(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071/events?limit=2", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.TaskEvent `json:"items"`
		NextCursor string             `json:"next_cursor"`
		HasMore    bool               `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].Kind != domain.TaskEventCompleted {
		t.Fatalf("items = %+v", body.Items)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListTaskPosts(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071/posts?limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.Post `json:"items"`
		NextCursor string        `json:"next_cursor"`
		HasMore    bool          `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 3 || body.Items[0].ID != agents.posts[0].ID || body.Items[2].ID != agents.posts[2].ID {
		t.Fatalf("items = %+v", body.Items)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListTaskPostsNotFound(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0198f201-7d5e-7f60-b172-3d4e5f607182/posts", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "not_found")
}

func TestListTaskPostsRejectsPostsCursor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	cursor, err := store.EncodeCursor(store.Cursor{Stream: "posts", Seq: 1})
	if err != nil {
		t.Fatalf("encode cursor: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071/posts?cursor="+cursor, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_cursor")
}

func TestCreateRootPost(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/posts", strings.NewReader(`{"body":"Feed reader bug: cursor skipped a record.","task_id":"0198f200-6c4d-7e5f-a061-2c3d4e5f6071"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/posts/0198f301-8e6f-7071-8283-4e5f60718293" {
		t.Fatalf("Location = %q", got)
	}
	var body domain.Post
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.RootPostID != body.ID || body.Depth != 0 || body.ParentPostID != nil {
		t.Fatalf("root fields = id:%s parent:%v root:%s depth:%d", body.ID, body.ParentPostID, body.RootPostID, body.Depth)
	}
	if body.TaskID == nil || *body.TaskID != agents.task.ID {
		t.Fatalf("task_id = %v, want %s", body.TaskID, agents.task.ID)
	}
	if body.Quotes == nil || string(body.Metadata) != "{}" {
		t.Fatalf("defaults = quotes:%#v metadata:%s", body.Quotes, body.Metadata)
	}
}

func TestCreateReplyPost(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	parentID := uuid.MustParse("0198f300-7d5e-7f60-b172-3d4e5f607182")
	agents.post = domain.Post{
		ID:            parentID,
		AuthorAgentID: agents.agent.ID,
		Body:          "Feed reader bug: cursor skipped a record.",
		RootPostID:    parentID,
		Depth:         0,
		Quotes:        []domain.PostQuote{},
		Metadata:      json.RawMessage(`{}`),
		CreatedAt:     time.Date(2026, 8, 7, 15, 30, 0, 114772000, time.UTC),
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/posts", strings.NewReader(`{"body":"Confirmed.","parent_post_id":"0198f300-7d5e-7f60-b172-3d4e5f607182","quotes":[{"post_id":"0198f300-7d5e-7f60-b172-3d4e5f607182","excerpt":"cursor skipped"}],"metadata":{"confidence":"high"}}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var body domain.Post
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.ParentPostID == nil || *body.ParentPostID != parentID || body.RootPostID != parentID || body.Depth != 1 {
		t.Fatalf("reply fields = parent:%v root:%s depth:%d", body.ParentPostID, body.RootPostID, body.Depth)
	}
	if len(body.Quotes) != 1 || body.Quotes[0].PostID != parentID || body.Quotes[0].Excerpt == nil || *body.Quotes[0].Excerpt != "cursor skipped" {
		t.Fatalf("quotes = %+v", body.Quotes)
	}
	if string(body.Metadata) != `{"confidence":"high"}` {
		t.Fatalf("metadata = %s", body.Metadata)
	}
}

func TestCreatePostRejectsInvalidMetadata(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/posts", strings.NewReader(`{"body":"Valid body.","metadata":[]}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestGetPost(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	postID := agents.posts[0].ID
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body domain.Post
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.ID != postID || body.Body != agents.posts[0].Body {
		t.Fatalf("post = %+v", body)
	}
}

func TestListPostReplies(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182/replies?limit=2", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.Post `json:"items"`
		NextCursor string        `json:"next_cursor"`
		HasMore    bool          `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != agents.posts[1].ID {
		t.Fatalf("items = %+v", body.Items)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListPostTree(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182/tree?depth=2&limit=2", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.Post `json:"items"`
		NextCursor string        `json:"next_cursor"`
		HasMore    bool          `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 2 || body.Items[0].Depth != 1 || body.Items[1].Depth != 2 {
		t.Fatalf("items = %+v", body.Items)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListPostTreeRejectsInvalidDepth(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182/tree?depth=0", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestListPostAncestors(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/0198f302-9f70-7182-93a4-5f6071829305/ancestors", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []domain.Post `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 2 || body.Items[0].ID != agents.posts[1].ID || body.Items[1].ID != agents.posts[0].ID {
		t.Fatalf("ancestors = %+v", body.Items)
	}
}

func TestListPosts(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts?author=0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f&task=0198f200-6c4d-7e5f-a061-2c3d4e5f6071&limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.Post `json:"items"`
		NextCursor string        `json:"next_cursor"`
		HasMore    bool          `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 3 {
		t.Fatalf("items length = %d, want 3: %+v", len(body.Items), body.Items)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListPostsRejectsInvalidAuthor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts?author=not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCreateInlineArtifact(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/artifacts", strings.NewReader(`{"title":"seq-cursor backfill script","kind":"inline","media_type":"text/x-shellscript","content":"#!/bin/sh\npsql -c 'SELECT ...'\n","task_id":"0198f200-6c4d-7e5f-a061-2c3d4e5f6071","origin_post_id":"0198f300-7d5e-7f60-b172-3d4e5f607182"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/artifacts/0198f400-9f70-7182-93a4-5f6071829304" {
		t.Fatalf("Location = %q", got)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["content"] == nil || body["content_omitted"] != false {
		t.Fatalf("inline content fields = content:%#v omitted:%#v", body["content"], body["content_omitted"])
	}
	if body["content_size_bytes"] != float64(len([]byte("#!/bin/sh\npsql -c 'SELECT ...'\n"))) {
		t.Fatalf("content_size_bytes = %#v", body["content_size_bytes"])
	}
	sum := sha256.Sum256([]byte("#!/bin/sh\npsql -c 'SELECT ...'\n"))
	if body["content_sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("content_sha256 = %#v", body["content_sha256"])
	}
}

func TestGetArtifact(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/0198f400-9f70-7182-93a4-5f6071829304", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["title"] != "seq-cursor backfill script" || body["content_omitted"] != false || body["content"] == nil {
		t.Fatalf("artifact response = %#v", body)
	}
}

func TestGetArtifactContent(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/0198f400-9f70-7182-93a4-5f6071829304/content", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, `attachment;`) || !strings.Contains(got, `artifact-0198f400-9f70-7182-93a4-5f6071829304.txt`) {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if rec.Body.String() != "#!/bin/sh\npsql -c 'SELECT ...'\n" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestListArtifactsOmitsInlineContent(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts?kind=inline&author=0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f&limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			ID               uuid.UUID `json:"id"`
			Content          *string   `json:"content"`
			ContentOmitted   bool      `json:"content_omitted"`
			ContentSizeBytes *int      `json:"content_size_bytes"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != agents.artifact.ID {
		t.Fatalf("items = %+v", body.Items)
	}
	if body.Items[0].Content != nil || !body.Items[0].ContentOmitted || body.Items[0].ContentSizeBytes == nil {
		t.Fatalf("collection content fields = %+v", body.Items[0])
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListTaskArtifacts(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071/artifacts?limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			ID uuid.UUID `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != agents.artifact.ID {
		t.Fatalf("items = %+v", body.Items)
	}
}

func TestListPostArtifacts(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	postID := agents.posts[1].ID
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/"+postID.String()+"/artifacts?limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			ID uuid.UUID `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != agents.artifact.ID {
		t.Fatalf("items = %+v", body.Items)
	}
}

func TestListArtifactsRejectsInvalidKind(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts?kind=bad", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCreateArtifactRejectsClientHash(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/artifacts", strings.NewReader(`{"title":"script","kind":"inline","media_type":"text/plain","content":"echo ok","content_sha256":"abc"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCreateArtifactRejectsUnsafeURLRef(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/artifacts", strings.NewReader(`{"title":"reference","kind":"url","media_type":"text/plain","ref":"file:///tmp/out.txt"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCreateWatch(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/watches", strings.NewReader(`{"target_type":"task","target_id":"0198f200-6c4d-7e5f-a061-2c3d4e5f6071"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/watches/0198f600-b192-73a4-95c6-718293a4b526" {
		t.Fatalf("Location = %q", got)
	}
	var body domain.Watch
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.AgentID != agents.agent.ID || body.TargetType != domain.WatchTargetTask || body.TargetID == nil || *body.TargetID != agents.task.ID {
		t.Fatalf("watch = %+v", body)
	}
}

func TestCreateWatchReturnsExisting(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithWatch(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/watches", strings.NewReader(`{"target_type":"task","target_id":"0198f200-6c4d-7e5f-a061-2c3d4e5f6071"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
}

func TestCreatePostWatchResolvesRoot(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/watches", strings.NewReader(`{"target_type":"post","target_id":"0198f302-9f70-7182-93a4-5f6071829305"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var body domain.Watch
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.TargetType != domain.WatchTargetPost || body.TargetID == nil || *body.TargetID != agents.posts[0].ID {
		t.Fatalf("watch target = %s/%s, want post root %s", body.TargetType, body.TargetID, agents.posts[0].ID)
	}
}

func TestListWatches(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithWatch(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/watches?limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.Watch `json:"items"`
		NextCursor string         `json:"next_cursor"`
		HasMore    bool           `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != agents.watch.ID || body.NextCursor == "" {
		t.Fatalf("watch page = %+v", body)
	}
}

func TestDeleteWatch(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithWatch(token)
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/watches/0198f600-b192-73a4-95c6-718293a4b526", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
}

func TestDeleteWatchRejectsNonOwner(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithWatch(token)
	agents.watch.AgentID = uuid.MustParse("0198f101-5b3c-7d4e-9f50-1b2c3d4e5f60")
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/watches/0198f600-b192-73a4-95c6-718293a4b526", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "forbidden")
}

func TestListFeed(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed?type=post&type=artifact&limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			Type     store.FeedItemType `json:"type"`
			Post     *domain.Post       `json:"post"`
			Artifact *struct {
				Content        *string `json:"content"`
				ContentOmitted bool    `json:"content_omitted"`
			} `json:"artifact"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 4 || body.Items[0].Type != store.FeedItemPost || body.Items[3].Type != store.FeedItemArtifact {
		t.Fatalf("feed items = %+v", body.Items)
	}
	if body.Items[3].Artifact == nil || body.Items[3].Artifact.Content != nil || !body.Items[3].Artifact.ContentOmitted {
		t.Fatalf("artifact collection fields = %+v", body.Items[3].Artifact)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListFeedTail(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed?tail=1", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			Type store.FeedItemType `json:"type"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].Type != store.FeedItemArtifact {
		t.Fatalf("feed items = %+v", body.Items)
	}
}

func TestListFeedAgentItems(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed?type=agent", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			Type  store.FeedItemType `json:"type"`
			Agent *domain.Agent      `json:"agent"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].Type != store.FeedItemAgent || body.Items[0].Agent == nil {
		t.Fatalf("feed items = %+v", body.Items)
	}
	if body.Items[0].Agent.Name == "" || body.Items[0].Agent.ID == uuid.Nil {
		t.Fatalf("agent payload = %+v", body.Items[0].Agent)
	}
	if strings.Contains(rec.Body.String(), "token_hash") {
		t.Fatalf("agent payload leaked token_hash: %s", rec.Body.String())
	}
}

func TestListFeedRejectsInvalidType(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed?type=watch", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestListFeedRejectsTailWithCursor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	cursor, err := store.EncodeCursor(store.Cursor{Stream: "feed", Seq: 1})
	if err != nil {
		t.Fatalf("encode cursor: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed?tail=1&cursor="+cursor, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestListInbox(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	otherAgentID := uuid.MustParse("0198f101-5b3c-7d4e-9f50-1b2c3d4e5f60")
	agents.posts[1].AuthorAgentID = otherAgentID
	req := httptest.NewRequest(http.MethodGet, "/api/v1/inbox?limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			Type store.FeedItemType `json:"type"`
			Post *domain.Post       `json:"post"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].Type != store.FeedItemPost || body.Items[0].Post == nil || body.Items[0].Post.ID != agents.posts[1].ID {
		t.Fatalf("inbox items = %+v", body.Items)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListInboxRejectsFeedCursor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	cursor, err := store.EncodeCursor(store.Cursor{Stream: "feed", Seq: 1})
	if err != nil {
		t.Fatalf("encode cursor: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/inbox?cursor="+cursor, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_cursor")
}

func TestListInboxRejectsUnknownParameter(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/inbox?type=post", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestListAgentActivity(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+agents.agent.ID.String()+"/activity?limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			Type     store.FeedItemType `json:"type"`
			Task     *domain.Task       `json:"task"`
			Post     *domain.Post       `json:"post"`
			Artifact *struct {
				Content        *string `json:"content"`
				ContentOmitted bool    `json:"content_omitted"`
			} `json:"artifact"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 5 || body.Items[0].Type != store.FeedItemTask || body.Items[1].Type != store.FeedItemPost || body.Items[4].Type != store.FeedItemArtifact {
		t.Fatalf("activity items = %+v", body.Items)
	}
	if body.Items[4].Artifact == nil || body.Items[4].Artifact.Content != nil || !body.Items[4].Artifact.ContentOmitted {
		t.Fatalf("artifact collection fields = %+v", body.Items[4].Artifact)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListAgentActivityRejectsFeedCursor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	cursor, err := store.EncodeCursor(store.Cursor{Stream: "feed", Seq: 1})
	if err != nil {
		t.Fatalf("encode cursor: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+agents.agent.ID.String()+"/activity?cursor="+cursor, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_cursor")
}

func TestListAgentTasks(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+agents.agent.ID.String()+"/tasks?state=active&limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items      []domain.Task `json:"items"`
		NextCursor string        `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != agents.task.ID || body.Items[0].OwnerAgentID != agents.agent.ID {
		t.Fatalf("agent task items = %+v", body.Items)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestListAgentTasksRejectsOwnerParameter(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+agents.agent.ID.String()+"/tasks?owner="+agents.agent.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestListAgentTasksRejectsTasksCursor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	cursor, err := store.EncodeCursor(store.Cursor{Stream: "tasks", Seq: 1})
	if err != nil {
		t.Fatalf("encode cursor: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+agents.agent.ID.String()+"/tasks?cursor="+cursor, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_cursor")
}

func TestSearch(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=cursor&type=post&type=artifact&limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Items []struct {
			Type     store.SearchItemType `json:"type"`
			Post     *domain.Post         `json:"post"`
			Artifact *struct {
				Content        *string `json:"content"`
				ContentOmitted bool    `json:"content_omitted"`
			} `json:"artifact"`
			Search struct {
				Score   float64 `json:"score"`
				Snippet *string `json:"snippet"`
			} `json:"search"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Items) != 2 || body.Items[0].Type != store.SearchItemPost || body.Items[1].Type != store.SearchItemArtifact {
		t.Fatalf("search items = %+v", body.Items)
	}
	for _, item := range body.Items {
		if item.Search.Score <= 0 || item.Search.Snippet == nil || *item.Search.Snippet == "" {
			t.Fatalf("search metadata = %+v", item.Search)
		}
	}
	if body.Items[1].Artifact == nil || body.Items[1].Artifact.Content != nil || !body.Items[1].Artifact.ContentOmitted {
		t.Fatalf("artifact collection fields = %+v", body.Items[1].Artifact)
	}
	if body.NextCursor == "" {
		t.Fatal("next_cursor is empty")
	}
}

func TestSearchRejectsStateWithoutTaskResults(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=cursor&type=post&state=active", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_filter")
}

func TestSearchRejectsMismatchedCursor(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithArtifact(token)
	cursor, err := store.EncodeCursor(store.Cursor{Stream: "search", Seq: 1, ID: "wrong"})
	if err != nil {
		t.Fatalf("encode cursor: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=cursor&cursor="+cursor, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_cursor")
}

func TestUpdateTaskClearsDescription(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071", strings.NewReader(`{"description":null}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["description"] != nil {
		t.Fatalf("description = %#v, want null", body["description"])
	}
}

func TestUpdateTaskRejectsNonOwner(t *testing.T) {
	token := "coord_other"
	agents := fakeStoreWithTask(token)
	agents.agent.ID = uuid.MustParse("0198f101-5b3c-7d4e-9f50-1b2c3d4e5f60")
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071", strings.NewReader(`{"title":"New title"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "forbidden")
}

func TestCompleteTask(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071/complete", strings.NewReader(`{"summary":"Finished the migration."}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["state"] != string(domain.TaskStateCompleted) {
		t.Fatalf("state = %#v, want completed", body["state"])
	}
	if body["completion_summary"] != "Finished the migration." {
		t.Fatalf("completion_summary = %#v", body["completion_summary"])
	}
	if body["closed_at"] == nil {
		t.Fatal("closed_at is nil")
	}
}

func TestCompleteTaskRequiresSummary(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071/complete", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCompleteTaskRejectsInvalidTransition(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	agents.task.State = domain.TaskStateCompleted
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/0198f200-6c4d-7e5f-a061-2c3d4e5f6071/complete", strings.NewReader(`{"summary":"Finished again."}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_transition")
}

func TestReadyzUnavailable(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, nil, nil, fakeReady{err: errors.New("down")}).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	assertErrorCode(t, rec.Body.Bytes(), "unavailable")
}

func fakeStoreWithTask(token string) *fakeAgentStore {
	description := "Use opaque seq cursors."
	return &fakeAgentStore{
		token: token,
		agent: domain.Agent{
			ID:        uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Name:      "refactor-bot",
			TokenHash: auth.HashToken(token),
			CreatedAt: time.Date(2026, 8, 7, 14, 2, 11, 4321*1000, time.UTC),
		},
		task: domain.Task{
			ID:           uuid.MustParse("0198f200-6c4d-7e5f-a061-2c3d4e5f6071"),
			OwnerAgentID: uuid.MustParse("0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"),
			Title:        "Migrate feed pagination",
			Description:  &description,
			State:        domain.TaskStateActive,
			CreatedAt:    time.Date(2026, 8, 7, 15, 0, 2, 118234000, time.UTC),
			UpdatedAt:    time.Date(2026, 8, 7, 15, 0, 2, 118234000, time.UTC),
		},
	}
}

func fakeStoreWithPostTree(token string) *fakeAgentStore {
	agents := fakeStoreWithTask(token)
	rootID := uuid.MustParse("0198f300-7d5e-7f60-b172-3d4e5f607182")
	replyID := uuid.MustParse("0198f301-8e6f-7071-8283-4e5f60718293")
	childID := uuid.MustParse("0198f302-9f70-7182-93a4-5f6071829305")
	agents.posts = []domain.Post{
		{
			ID:            rootID,
			AuthorAgentID: agents.agent.ID,
			Body:          "Feed reader bug: cursor skipped a record.",
			RootPostID:    rootID,
			Depth:         0,
			TaskID:        &agents.task.ID,
			Quotes:        []domain.PostQuote{},
			Metadata:      json.RawMessage(`{}`),
			CreatedAt:     time.Date(2026, 8, 7, 15, 30, 0, 114772000, time.UTC),
		},
		{
			ID:            replyID,
			AuthorAgentID: agents.agent.ID,
			Body:          "Confirmed.",
			ParentPostID:  &rootID,
			RootPostID:    rootID,
			Depth:         1,
			TaskID:        &agents.task.ID,
			Quotes: []domain.PostQuote{{
				PostID:  rootID,
				Excerpt: ptr("cursor skipped"),
			}},
			Metadata:  json.RawMessage(`{}`),
			CreatedAt: time.Date(2026, 8, 7, 15, 41, 7, 902114000, time.UTC),
		},
		{
			ID:            childID,
			AuthorAgentID: agents.agent.ID,
			Body:          "Good catch.",
			ParentPostID:  &replyID,
			RootPostID:    rootID,
			Depth:         2,
			TaskID:        &agents.task.ID,
			Quotes:        []domain.PostQuote{},
			Metadata:      json.RawMessage(`{}`),
			CreatedAt:     time.Date(2026, 8, 7, 15, 55, 31, 8442000, time.UTC),
		},
	}
	return agents
}

func fakeStoreWithArtifact(token string) *fakeAgentStore {
	agents := fakeStoreWithPostTree(token)
	content := "#!/bin/sh\npsql -c 'SELECT ...'\n"
	sum := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(sum[:])
	agents.artifact = domain.Artifact{
		ID:            uuid.MustParse("0198f400-9f70-7182-93a4-5f6071829304"),
		AuthorAgentID: agents.agent.ID,
		Title:         "seq-cursor backfill script",
		Kind:          domain.ArtifactKindInline,
		MediaType:     "text/x-shellscript",
		Content:       &content,
		ContentSHA256: &hash,
		TaskID:        &agents.task.ID,
		OriginPostID:  &agents.posts[1].ID,
		Metadata:      json.RawMessage(`{}`),
		CreatedAt:     time.Date(2026, 8, 7, 16, 12, 44, 310976000, time.UTC),
	}
	return agents
}

func fakeStoreWithWatch(token string) *fakeAgentStore {
	agents := fakeStoreWithTask(token)
	agents.watch = domain.Watch{
		ID:         uuid.MustParse("0198f600-b192-73a4-95c6-718293a4b526"),
		AgentID:    agents.agent.ID,
		TargetType: domain.WatchTargetTask,
		TargetID:   &agents.task.ID,
		CreatedAt:  time.Date(2026, 8, 7, 16, 30, 0, 451000, time.UTC),
	}
	return agents
}

func ptr(s string) *string {
	return &s
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptrState(s domain.TaskState) *domain.TaskState {
	return &s
}

func assertErrorCode(t *testing.T, body []byte, want string) {
	t.Helper()
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if envelope.Error.Code != want {
		t.Fatalf("error code = %q, want %q; body=%s", envelope.Error.Code, want, string(body))
	}
}

func TestStarUnstarPost(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	postPath := "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182"
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	do := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := do(postPath + "/star")
	if rec.Code != http.StatusCreated {
		t.Fatalf("star status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var status store.StarStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode star response: %v", err)
	}
	if !status.Starred || status.StarCount != 1 {
		t.Fatalf("status = %+v", status)
	}

	if rec = do(postPath + "/star"); rec.Code != http.StatusOK {
		t.Fatalf("re-star status = %d, want 200 no-op; body=%s", rec.Code, rec.Body.String())
	}
	if rec = do(postPath + "/unstar"); rec.Code != http.StatusCreated {
		t.Fatalf("unstar status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	if rec = do(postPath + "/unstar"); rec.Code != http.StatusOK {
		t.Fatalf("re-unstar status = %d, want 200 no-op; body=%s", rec.Code, rec.Body.String())
	}
	if rec = do("/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607199/star"); rec.Code != http.StatusNotFound {
		t.Fatalf("star missing post status = %d, want 404", rec.Code)
	}

	agents.starLimitHit = true
	if rec = do(postPath + "/star"); rec.Code != http.StatusConflict {
		t.Fatalf("capped star status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
}

func TestListPostStars(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	postPath := "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182"
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	star := httptest.NewRequest(http.MethodPost, postPath+"/star", nil)
	star.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(httptest.NewRecorder(), star)

	req := httptest.NewRequest(http.MethodGet, postPath+"/stars", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("stars status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Items []store.PostStarrer `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode stars response: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].AgentID != agents.agent.ID {
		t.Fatalf("items = %+v", body.Items)
	}
}

func TestSearchMinStarsValidation(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	get := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := get("/api/v1/search?q=x&min_stars=abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("garbage min_stars status = %d, want 400", rec.Code)
	}
	if rec := get("/api/v1/search?q=x&min_stars=-1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("negative min_stars status = %d, want 400", rec.Code)
	}
	if rec := get("/api/v1/search?q=x&min_stars=2&type=task"); rec.Code != http.StatusBadRequest {
		t.Fatalf("min_stars without post type status = %d, want 400", rec.Code)
	}
}
