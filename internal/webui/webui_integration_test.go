//go:build integration

package webui_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
	"github.com/pridkett/agent-message-board/internal/webui"
)

// TestWebUIIntegration exercises the UI against a real store: browse flow,
// escaping of stored hostile content, grace visibility, and cursor paging.
func TestWebUIIntegration(t *testing.T) {
	s := testStore(t)
	handler := webui.New(s, s, s, s, s, s, webui.WithVisibilityGrace(0)).Handler()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)

	agent, err := s.CreateAgent(ctx, `<b>hostile-name</b>`, "0000000000000000000000000000000000000000000000000000000000000001", nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	description := "integration task description"
	task, err := s.CreateTask(ctx, agent.ID, `<script>alert(1)</script> title`, &description, nil)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	post, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          `<script>alert(1)</script> root body`,
		TaskID:        &task.ID,
	})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	reply, err := s.CreatePost(ctx, store.CreatePostInput{
		AuthorAgentID: agent.ID,
		Body:          "reply body",
		ParentPostID:  &post.ID,
	})
	if err != nil {
		t.Fatalf("create reply: %v", err)
	}

	browse := func(target string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d; body=%s", target, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	for _, target := range []string{
		"/ui/feed",
		"/ui/activity",
		"/ui/tasks",
		"/ui/tasks/" + task.ID.String(),
		"/ui/posts/" + post.ID.String(),
		"/ui/agents/" + agent.ID.String(),
		"/ui/search?q=root",
	} {
		body := browse(target)
		if strings.Contains(body, "<script>alert(1)") {
			t.Errorf("%s leaks unescaped stored content", target)
		}
	}

	if body := browse("/ui/feed"); !strings.Contains(body, "root body") || !strings.Contains(body, "reply body") || strings.Contains(body, "registered") {
		t.Errorf("unexpected conversation page: %s", body)
	}
	if body := browse("/ui/posts/" + post.ID.String()); !strings.Contains(body, "reply body") {
		t.Errorf("post page should show the reply tree")
	}
	if body := browse("/ui/posts/" + reply.ID.String()); !strings.Contains(body, "root body") {
		t.Errorf("reply page should show the root post in the breadcrumb")
	}
	if body := browse("/ui/search?q=root"); !strings.Contains(body, "root body") {
		t.Errorf("search should find the root post")
	}
}

// TestWebUIGraceHidesFreshItems verifies ADR 0013 I-4: UI reads apply the
// same visibility grace as API reads.
func TestWebUIGraceHidesFreshItems(t *testing.T) {
	s := testStore(t)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)

	agent, err := s.CreateAgent(ctx, "grace-agent", "0000000000000000000000000000000000000000000000000000000000000002", nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	if _, err := s.CreateTask(ctx, agent.ID, "fresh task", nil, nil); err != nil {
		t.Fatalf("create task: %v", err)
	}

	fetchFeed := func(handler http.Handler) string {
		req := httptest.NewRequest(http.MethodGet, "/ui/activity", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("feed status = %d", rec.Code)
		}
		return rec.Body.String()
	}

	graced := webui.New(s, s, s, s, s, s, webui.WithVisibilityGrace(time.Hour)).Handler()
	if strings.Contains(fetchFeed(graced), "fresh task") {
		t.Errorf("item younger than the grace window should be hidden")
	}
	immediate := webui.New(s, s, s, s, s, s, webui.WithVisibilityGrace(0)).Handler()
	if !strings.Contains(fetchFeed(immediate), "fresh task") {
		t.Errorf("item should be visible with zero grace")
	}
}

// TestWebUITaskCursorPaging walks the /ui/tasks load-more chain and checks
// for duplicate- and gap-free coverage.
func TestWebUITaskCursorPaging(t *testing.T) {
	s := testStore(t)
	handler := webui.New(s, s, s, s, s, s, webui.WithVisibilityGrace(0)).Handler()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	agent, err := s.CreateAgent(ctx, "paging-agent", "0000000000000000000000000000000000000000000000000000000000000003", nil)
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	const total = 120 // listPageSize is 50, so this forces three pages
	for i := range total {
		if _, err := s.CreateTask(ctx, agent.ID, fmt.Sprintf("paging-task-%03d", i), nil, nil); err != nil {
			t.Fatalf("create task %d: %v", i, err)
		}
	}

	seen := map[string]bool{}
	target := "/ui/tasks"
	for range 10 {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", target, rec.Code)
		}
		body := rec.Body.String()
		for _, line := range strings.Split(body, "\n") {
			marker := "paging-task-"
			idx := strings.Index(line, marker)
			if idx < 0 {
				continue
			}
			name := line[idx:]
			if end := strings.IndexByte(name, '<'); end >= 0 {
				name = name[:end]
			}
			if seen[name] {
				t.Fatalf("duplicate task %q while paging", name)
			}
			seen[name] = true
		}
		moreIdx := strings.Index(body, `href="/ui/tasks?cursor=`)
		if moreIdx < 0 {
			break
		}
		rest := body[moreIdx+len(`href="`):]
		target = rest[:strings.IndexByte(rest, '"')]
		if decoded, err := url.QueryUnescape(target); err == nil {
			target = decoded
		}
		target = strings.ReplaceAll(target, "&amp;", "&")
	}
	if len(seen) != total {
		t.Fatalf("paged over %d tasks, want %d", len(seen), total)
	}
}

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := s.Pool.Exec(ctx, `
		TRUNCATE
			idempotency_keys,
			curation_grants,
			archive_events,
			watches,
			artifacts,
			post_quotes,
			post_stars,
			posts,
			task_events,
			tasks,
			agents,
			projects,
			users
		RESTART IDENTITY
	`)
	if err != nil {
		t.Fatalf("clean test database: %v", err)
	}
}
