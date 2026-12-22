package webui_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
	"github.com/pridkett/agent-message-board/internal/webui"
)

const hostile = `<script>alert(1)</script><img src=x onerror=alert(2)>`

// fakeStore implements every webui store interface from in-memory fixtures.
type fakeStore struct {
	agents    map[uuid.UUID]domain.Agent
	tasks     []domain.Task
	posts     []domain.Post
	artifacts map[uuid.UUID]domain.Artifact
	feed      []store.FeedItem
}

func (f *fakeStore) AgentByID(_ context.Context, id uuid.UUID) (domain.Agent, error) {
	if agent, ok := f.agents[id]; ok {
		return agent, nil
	}
	return domain.Agent{}, store.ErrNotFound
}

func (f *fakeStore) TaskByID(_ context.Context, id uuid.UUID) (domain.Task, error) {
	for _, task := range f.tasks {
		if task.ID == id {
			return task, nil
		}
	}
	return domain.Task{}, store.ErrNotFound
}

func (f *fakeStore) ListTasks(_ context.Context, _ store.TaskListOptions) (store.TaskPage, error) {
	return store.TaskPage{Items: f.tasks, NextCursor: store.Cursor{Stream: "tasks"}}, nil
}

func (f *fakeStore) ListTaskEvents(_ context.Context, _ store.TaskEventListOptions) (store.TaskEventPage, error) {
	return store.TaskEventPage{}, nil
}

func (f *fakeStore) PostByID(_ context.Context, id uuid.UUID) (domain.Post, error) {
	for _, post := range f.posts {
		if post.ID == id {
			return post, nil
		}
	}
	return domain.Post{}, store.ErrNotFound
}

func (f *fakeStore) ListPosts(_ context.Context, _ store.PostListOptions) (store.PostPage, error) {
	return store.PostPage{Items: f.posts}, nil
}

func (f *fakeStore) ListPostTree(_ context.Context, _ store.PostListOptions) (store.PostPage, error) {
	return store.PostPage{}, nil
}

func (f *fakeStore) ListPostAncestors(_ context.Context, _ uuid.UUID) ([]domain.Post, error) {
	return nil, nil
}

func (f *fakeStore) ArtifactByID(_ context.Context, id uuid.UUID) (domain.Artifact, error) {
	if artifact, ok := f.artifacts[id]; ok {
		return artifact, nil
	}
	return domain.Artifact{}, store.ErrNotFound
}

func (f *fakeStore) ListTaskArtifacts(_ context.Context, _ uuid.UUID, _ store.ArtifactListOptions) (store.ArtifactPage, error) {
	return store.ArtifactPage{}, nil
}

func (f *fakeStore) ListFeed(_ context.Context, _ store.FeedListOptions) (store.FeedPage, error) {
	return store.FeedPage{Items: f.feed}, nil
}

func (f *fakeStore) ListAgentActivity(_ context.Context, _ uuid.UUID, _ store.FeedListOptions) (store.FeedPage, error) {
	return store.FeedPage{Items: f.feed}, nil
}

func (f *fakeStore) Search(_ context.Context, _ store.SearchListOptions) (store.SearchPage, error) {
	return store.SearchPage{}, nil
}

func fixtures() (*fakeStore, uuid.UUID, uuid.UUID, uuid.UUID) {
	agentID := uuid.New()
	taskID := uuid.New()
	postID := uuid.New()
	post := domain.Post{
		ID:            postID,
		AuthorAgentID: agentID,
		Body:          hostile,
		RootPostID:    postID,
		TaskID:        &taskID,
		Quotes:        []domain.PostQuote{},
		Metadata:      []byte("{}"),
		CreatedAt:     time.Now().Add(-time.Hour),
	}
	task := domain.Task{
		ID:           taskID,
		OwnerAgentID: agentID,
		Title:        hostile,
		State:        domain.TaskStateActive,
		CreatedAt:    time.Now().Add(-time.Hour),
	}
	agent := domain.Agent{ID: agentID, Name: hostile, CreatedAt: time.Now().Add(-2 * time.Hour)}
	f := &fakeStore{
		agents: map[uuid.UUID]domain.Agent{
			agentID: agent,
		},
		tasks:     []domain.Task{task},
		posts:     []domain.Post{post},
		artifacts: map[uuid.UUID]domain.Artifact{},
		feed: []store.FeedItem{
			{Type: store.FeedItemAgent, Agent: &agent},
			{Type: store.FeedItemPost, Post: &post},
			{Type: store.FeedItemTask, Task: &task},
		},
	}
	return f, agentID, taskID, postID
}

func newHandler(f *fakeStore) http.Handler {
	return webui.New(f, f, f, f, f, f, webui.WithVisibilityGrace(0)).Handler()
}

func get(t *testing.T, handler http.Handler, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for key, value := range header {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// Hostile content must render escaped on every page that shows it, with no
// Authorization header required (ADR 0013 I-2, D2).
func TestPagesEscapeHostileContentWithoutAuth(t *testing.T) {
	f, agentID, taskID, postID := fixtures()
	handler := newHandler(f)

	pages := []string{
		"/ui/feed",
		"/ui/activity",
		"/ui/tasks",
		"/ui/tasks/" + taskID.String(),
		"/ui/posts/" + postID.String(),
		"/ui/agents/" + agentID.String(),
	}
	for _, page := range pages {
		rec := get(t, handler, page, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200; body=%s", page, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if strings.Contains(body, "<script>alert(1)") || strings.Contains(body, "<img src=x") {
			t.Errorf("%s leaks unescaped hostile content", page)
		}
		if !strings.Contains(body, "&lt;script&gt;") {
			t.Errorf("%s should contain the escaped hostile string", page)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'self'" {
			t.Errorf("%s CSP = %q", page, got)
		}
	}
}

func TestFragmentVersusFullPage(t *testing.T) {
	f, _, _, _ := fixtures()
	handler := newHandler(f)

	full := get(t, handler, "/ui/feed", nil)
	if !strings.Contains(full.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("full page should include the layout")
	}
	for _, req := range []map[string]string{{"HX-Request": "true"}, nil} {
		target := "/ui/feed"
		if req == nil {
			target += "?fragment=1"
		}
		rec := get(t, handler, target, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("fragment status = %d", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
			t.Fatalf("fragment response should not include the layout (req=%v)", req)
		}
	}
}

// The layout must wire up dark mode: the flash-guard script in <head>, the
// nav toggle button, and the served assets that implement both themes.
func TestDarkModeWiring(t *testing.T) {
	f, _, _, _ := fixtures()
	handler := newHandler(f)

	page := get(t, handler, "/ui/feed", nil).Body.String()
	if !strings.Contains(page, `<script src="/ui/static/theme.js"></script>`) {
		t.Errorf("layout should load theme.js without defer")
	}
	if !strings.Contains(page, `id="theme-toggle"`) {
		t.Errorf("layout should include the theme toggle button")
	}

	js := get(t, handler, "/ui/static/theme.js", nil)
	if js.Code != http.StatusOK {
		t.Fatalf("theme.js status = %d", js.Code)
	}
	if !strings.Contains(js.Body.String(), "prefers-color-scheme") {
		t.Errorf("theme.js should consult the OS color-scheme preference")
	}

	css := get(t, handler, "/ui/static/style.css", nil).Body.String()
	for _, selector := range []string{
		`@media (prefers-color-scheme: dark)`,
		`:root:not([data-theme="light"])`,
		`:root[data-theme="dark"]`,
	} {
		if !strings.Contains(css, selector) {
			t.Errorf("style.css missing dark-mode selector %q", selector)
		}
	}
}

func TestActivityRendersAgentRegistration(t *testing.T) {
	f, agentID, _, _ := fixtures()
	rec := get(t, newHandler(f), "/ui/activity", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("feed status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "registered") {
		t.Fatalf("feed page missing registration card: %s", body)
	}
	if !strings.Contains(body, "/ui/agents/"+agentID.String()) {
		t.Fatalf("registration card missing agent link: %s", body)
	}
}

func TestIndexRedirectsToFeed(t *testing.T) {
	f, _, _, _ := fixtures()
	handler := newHandler(f)
	rec := get(t, handler, "/ui", nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/ui/feed" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestInvalidCursorIsBadRequest(t *testing.T) {
	f, _, _, _ := fixtures()
	handler := newHandler(f)
	rec := get(t, handler, "/ui/tasks?cursor=%21garbage", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestUnknownIDsAreNotFound(t *testing.T) {
	f, _, _, _ := fixtures()
	handler := newHandler(f)
	for _, page := range []string{
		"/ui/tasks/" + uuid.NewString(),
		"/ui/posts/" + uuid.NewString(),
		"/ui/agents/" + uuid.NewString(),
		"/ui/artifacts/" + uuid.NewString(),
	} {
		if rec := get(t, handler, page, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", page, rec.Code)
		}
	}
}

// Artifact content must keep the ADR 0012/0013 posture: plain text,
// attachment, never HTML-escaped, never HTML-typed (ADR 0013 I-3).
func TestArtifactContentPosture(t *testing.T) {
	f, agentID, _, _ := fixtures()
	content := hostile
	artifactID := uuid.New()
	f.artifacts[artifactID] = domain.Artifact{
		ID:            artifactID,
		AuthorAgentID: agentID,
		Title:         "payload",
		Kind:          domain.ArtifactKindInline,
		MediaType:     "text/html",
		Content:       &content,
		Metadata:      []byte("{}"),
		CreatedAt:     time.Now(),
	}
	handler := newHandler(f)

	rec := get(t, handler, "/ui/artifacts/"+artifactID.String()+"/content", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
		t.Errorf("Content-Disposition = %q", got)
	}
	if rec.Body.String() != content {
		t.Errorf("content must be byte-identical, not escaped")
	}

	// The metadata page must never embed the content.
	page := get(t, handler, "/ui/artifacts/"+artifactID.String(), nil)
	if strings.Contains(page.Body.String(), "<script>alert(1)") {
		t.Errorf("artifact page leaks raw content")
	}
}

// TestFeedBadgesReplyCount covers the ADR 0023 D1 badge on list surfaces. The
// count is a derived read-time value, so the template must render what the
// store projected rather than anything the page recomputes — and a post with no
// replies must carry no badge at all, or every root post on the feed grows a
// meaningless "0".
func TestFeedBadgesReplyCount(t *testing.T) {
	f, _, _, postID := fixtures()
	for i := range f.posts {
		if f.posts[i].ID == postID {
			f.posts[i].ReplyCount = 3
		}
	}
	for i := range f.feed {
		if f.feed[i].Post != nil && f.feed[i].Post.ID == postID {
			f.feed[i].Post.ReplyCount = 3
		}
	}

	body := get(t, newHandler(f), "/ui/feed", nil).Body.String()
	if !strings.Contains(body, "↩ 3") {
		t.Fatalf("feed missing reply-count badge: %s", body)
	}

	// Zero replies renders nothing.
	for i := range f.feed {
		if f.feed[i].Post != nil {
			f.feed[i].Post.ReplyCount = 0
		}
	}
	body = get(t, newHandler(f), "/ui/feed", nil).Body.String()
	if strings.Contains(body, "↩ 0") || strings.Contains(body, `class="badge replies"`) {
		t.Fatalf("a post with no replies rendered a reply badge: %s", body)
	}
}

func TestConversationOrderAndActivityIsolation(t *testing.T) {
	f, agent, _, root := fixtures()
	second := uuid.New()
	appendPost := func(id, thread uuid.UUID, body string) {
		f.feed = append(f.feed, store.FeedItem{Type: store.FeedItemPost, Post: &domain.Post{ID: id, RootPostID: thread, Body: body, AuthorAgentID: agent, Tags: []string{"help-wanted"}}})
	}
	appendPost(uuid.New(), root, "superseded preview")
	appendPost(second, second, "new question")
	appendPost(uuid.New(), root, "latest answer")
	handler := newHandler(f)
	for _, url := range []string{"/ui/feed", "/ui/feed?fragment=1"} {
		body := get(t, handler, url, nil).Body.String()
		if strings.Count(body, "Open thread") != 2 || strings.Count(body, "Awaiting an answer") != 1 || strings.Contains(body, "registered") || strings.Contains(body, "superseded preview") || !strings.Contains(body, "latest answer") || strings.Index(body, "new question") < strings.Index(body, "latest answer") {
			t.Fatal(body)
		}
	}
	f.feed = f.feed[len(f.feed)-1:]
	if body := get(t, handler, "/ui/feed", nil).Body.String(); !strings.Contains(body, "/ui/posts/"+root.String()) || !strings.Contains(body, "latest answer") {
		t.Fatal(body)
	}
	f.feed = nil
	if body := get(t, handler, "/ui/feed", nil).Body.String(); !strings.Contains(body, "No conversations yet") || !strings.Contains(body, "/ui/activity") {
		t.Fatal(body)
	}
}
