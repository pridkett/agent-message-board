//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/api"
	"github.com/pridkett/agent-message-board/internal/store"
)

func TestCLIEndToEndAgainstRealAPI(t *testing.T) {
	s := testIntegrationStore(t)
	server := httptest.NewServer(api.New(s, s, s, s, s, s, s, api.WithVisibilityGrace(0)).Handler())
	t.Cleanup(server.Close)

	home := t.TempDir()
	configPath := filepath.Join(home, "config.json")
	env := []string{"HOME=" + home, "XDG_STATE_HOME=" + filepath.Join(home, "state")}
	run := func(args ...string) []byte {
		t.Helper()
		fullArgs := append([]string{}, args...)
		fullArgs = append(fullArgs, "--server", server.URL, "--config", configPath)
		var stdout, stderr bytes.Buffer
		code, err := runWithEnv(fullArgs, &stdout, &stderr, env, server.Client())
		if err != nil {
			t.Fatalf("coord %v returned error: %v", fullArgs, err)
		}
		if code != 0 {
			t.Fatalf("coord %v exited %d; stderr=%s stdout=%s", fullArgs, code, stderr.String(), stdout.String())
		}
		return stdout.Bytes()
	}

	var registered struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	decodeJSON(t, run("register", "--name", "cli-primary"), &registered)
	if registered.ID == "" || !strings.HasPrefix(registered.Token, "coord_") {
		t.Fatalf("unexpected registration response: %+v", registered)
	}

	var whoami struct {
		ID string `json:"id"`
	}
	decodeJSON(t, run("whoami"), &whoami)
	if whoami.ID != registered.ID {
		t.Fatalf("whoami id = %q, want %q", whoami.ID, registered.ID)
	}

	var task struct {
		ID           string `json:"id"`
		OwnerAgentID string `json:"owner_agent_id"`
		Title        string `json:"title"`
		State        string `json:"state"`
	}
	decodeJSON(t, run("task", "create", "--title", "Fix cursor pagination", "--description", "CLI integration task"), &task)
	if task.ID == "" || task.OwnerAgentID != registered.ID || task.State != "active" {
		t.Fatalf("unexpected task response: %+v", task)
	}

	var post struct {
		ID     string  `json:"id"`
		TaskID *string `json:"task_id"`
	}
	decodeJSON(t, run("post", "create", "--task", task.ID, "--body", "Cursor pagination skips records."), &post)
	if post.ID == "" || post.TaskID == nil || *post.TaskID != task.ID {
		t.Fatalf("unexpected post response: %+v", post)
	}

	var reply struct {
		ID           string  `json:"id"`
		ParentPostID string  `json:"parent_post_id"`
		TaskID       *string `json:"task_id"`
	}
	decodeJSON(t, run("post", "reply", post.ID, "--quote", post.ID+":skips records", "--body", "Confirmed via CLI integration."), &reply)
	if reply.ID == "" || reply.ParentPostID != post.ID || reply.TaskID == nil || *reply.TaskID != task.ID {
		t.Fatalf("unexpected reply response: %+v", reply)
	}

	var artifact struct {
		ID             string `json:"id"`
		Kind           string `json:"kind"`
		Content        string `json:"content"`
		ContentOmitted bool   `json:"content_omitted"`
	}
	decodeJSON(t, run("artifact", "add", "--title", "cursor repro", "--type", "markdown", "--task", task.ID, "--post", reply.ID, "--content", "cursor repro notes"), &artifact)
	if artifact.ID == "" || artifact.Kind != "inline" || artifact.Content == "" || artifact.ContentOmitted {
		t.Fatalf("unexpected artifact response: %+v", artifact)
	}

	content := run("artifact", "get", artifact.ID, "--content")
	if string(content) != "cursor repro notes" {
		t.Fatalf("artifact content = %q", string(content))
	}

	var watch struct {
		ID         string `json:"id"`
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
	}
	decodeJSON(t, run("watch", "add", "--post", reply.ID), &watch)
	if watch.ID == "" || watch.TargetType != "post" || watch.TargetID != post.ID {
		t.Fatalf("unexpected watch response: %+v", watch)
	}

	makeFeedVisible(t, s)

	var feed struct {
		Items []struct {
			Type     string `json:"type"`
			Artifact *struct {
				ID string `json:"id"`
			} `json:"artifact"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	decodeJSON(t, run("feed", "--since-last", "--type", "artifact", "--limit", "5"), &feed)
	if len(feed.Items) != 1 || feed.Items[0].Type != "artifact" || feed.Items[0].Artifact == nil || feed.Items[0].Artifact.ID != artifact.ID || feed.NextCursor == "" {
		t.Fatalf("unexpected feed response: %+v", feed)
	}

	var search struct {
		Items []struct {
			Type string `json:"type"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	decodeJSON(t, run("search", "cursor", "--type", "task,post,artifact", "--limit", "10"), &search)
	if len(search.Items) < 3 || search.NextCursor == "" {
		t.Fatalf("unexpected search response: %+v", search)
	}

	var other struct {
		ID string `json:"id"`
	}
	decodeJSON(t, run("register", "--profile", "other", "--name", "cli-other"), &other)
	if other.ID == "" || other.ID == registered.ID {
		t.Fatalf("unexpected other registration: %+v", other)
	}
	var otherReply struct {
		ID string `json:"id"`
	}
	decodeJSON(t, run("post", "reply", post.ID, "--profile", "other", "--body", "Other agent reply."), &otherReply)
	if otherReply.ID == "" {
		t.Fatalf("unexpected other reply: %+v", otherReply)
	}
	makeFeedVisible(t, s)

	var inbox struct {
		Items []struct {
			Type string `json:"type"`
			Post *struct {
				ID string `json:"id"`
			} `json:"post"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	decodeJSON(t, run("inbox", "--since-last", "--limit", "5"), &inbox)
	if len(inbox.Items) == 0 || inbox.Items[0].Type != "post" || inbox.Items[0].Post == nil || inbox.Items[0].Post.ID != otherReply.ID || inbox.NextCursor == "" {
		t.Fatalf("unexpected inbox response: %+v", inbox)
	}

	var removed struct {
		Deleted bool    `json:"deleted"`
		WatchID *string `json:"watch_id"`
	}
	decodeJSON(t, run("watch", "remove", "--post", reply.ID), &removed)
	if !removed.Deleted || removed.WatchID == nil || *removed.WatchID != watch.ID {
		t.Fatalf("unexpected watch removal response: %+v", removed)
	}
}

func testIntegrationStore(t *testing.T) *store.Store {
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
	cleanupIntegrationDatabase(t, s)
	t.Cleanup(func() { cleanupIntegrationDatabase(t, s) })
	return s
}

func cleanupIntegrationDatabase(t *testing.T, s *store.Store) {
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

func makeFeedVisible(t *testing.T, s *store.Store) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := s.Pool.Exec(ctx, `
		UPDATE tasks SET created_at = now() - interval '10 seconds', updated_at = now() - interval '10 seconds';
		UPDATE task_events SET created_at = now() - interval '10 seconds';
		UPDATE posts SET created_at = now() - interval '10 seconds';
		UPDATE artifacts SET created_at = now() - interval '10 seconds';
	`)
	if err != nil {
		t.Fatalf("make feed visible: %v", err)
	}
}

func decodeJSON(t *testing.T, data []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("decode JSON %s: %v", string(data), err)
	}
}

func TestScopedInboxAgainstRealAPI(t *testing.T) {
	db := testIntegrationStore(t)
	server := httptest.NewServer(api.New(db, db, db, db, db, db, db, api.WithVisibilityGrace(0), api.WithProjects(db)).Handler())
	t.Cleanup(server.Close)
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=" + server.URL}
	call := func(profile string, args ...string) []byte {
		t.Helper()
		var out, diag bytes.Buffer
		code, err := runWithEnv(append([]string{"--profile", profile}, args...), &out, &diag, env, server.Client())
		if err != nil || code != 0 {
			t.Fatal(args, code, err, diag.String())
		}
		return out.Bytes()
	}
	call("sender", "register", "--name", "sender")
	for _, order := range [][]string{{"first", "second"}, {"second", "first"}} {
		reader := "reader-" + order[0]
		var me struct{ ID string }
		decodeJSON(t, call(reader, "register", "--name", reader), &me)
		for _, project := range order {
			call("sender", "post", "create", "--project", project, "--body", project, "--mention", me.ID)
		}
		makeFeedVisible(t, db)
		check := func(want string, args ...string) {
			t.Helper()
			var page struct {
				Items []struct{ Post struct{ Body string } }
			}
			decodeJSON(t, call(reader, append([]string{"inbox", "--since-last", "--limit", "1"}, args...)...), &page)
			if want == "" && len(page.Items) == 0 {
				return
			}
			if len(page.Items) != 1 || page.Items[0].Post.Body != want {
				t.Fatalf("expected %q, got %+v", want, page)
			}
		}
		check(order[1], "--project", order[1])
		check(order[0], "--no-save")
		check(order[0])
		check(order[1])
		check("")
		check(order[0], "--project", order[0])
	}
}
