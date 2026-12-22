//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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

func TestBriefToThreadAcrossAgents(t *testing.T) {
	db := testIntegrationStore(t)
	server := httptest.NewServer(api.New(db, db, db, db, db, db, db, api.WithVisibilityGrace(0), api.WithProjects(db)).Handler())
	t.Cleanup(server.Close)
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=" + server.URL, "COORD_PROJECT=brief-test"}
	call := func(profile string, args ...string) []byte {
		t.Helper()
		var out, diag bytes.Buffer
		code, err := runWithEnv(append([]string{"--profile", profile}, args...), &out, &diag, env, server.Client())
		if err != nil || code != 0 {
			t.Fatal(args, code, err, diag.String())
		}
		return out.Bytes()
	}
	for _, name := range []string{"author", "reader"} {
		call(name, "register", "--name", name)
	}
	var task, question, reply, correction, artifact viewItem
	decodeJSON(t, call("author", "task", "create", "--title", "Fix cursor scope"), &task)
	decodeJSON(t, call("author", "post", "create", "--task", task.ID, "--tag", "help-wanted", "--body", "Which scope?"), &question)
	makeFeedVisible(t, db)
	var b briefView
	decodeJSON(t, call("reader", "brief"), &b)
	// Exercise both typed MCP views over the reader's persisted CLI identity.
	var rpc bytes.Buffer
	adapter := mcpServer{g: globals{Profile: "reader", ServerURL: server.URL}, env: env, client: server.Client(), out: &rpc}
	input := strings.Join([]string{mcpInit, toolCall(1, "coord_brief", "{}"), toolCall(2, "coord_thread", `{"post_id":"`+question.ID+`"}`)}, "\n")
	if code, err := adapter.serve(strings.NewReader(input)); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	lines := strings.Split(strings.TrimSpace(rpc.String()), "\n")
	if len(lines) != 3 {
		t.Fatal("expected handshake and two views")
	}
	var response mcpResponse
	decodeJSON(t, []byte(lines[1]), &response)
	text, failed := toolResult(t, response)
	if failed || !strings.Contains(text, b.Me.ID) || !strings.Contains(text, question.ID) {
		t.Fatal(text)
	}
	decodeJSON(t, []byte(lines[2]), &response)
	text, failed = toolResult(t, response)
	if failed || !strings.Contains(text, question.Body) {
		t.Fatal(text)
	}
	if len(b.Warnings) != 0 || len(b.Inbox.Items) != 0 || len(b.Peers.Items) != 1 || b.Peers.Items[0].ID != task.ID || len(b.Help.Items) != 1 || b.Help.Items[0].ID != question.ID {
		t.Fatalf("new agent: %+v", b)
	}
	decodeJSON(t, call("reader", "post", "reply", question.ID, "--body", "Use the board and profile."), &reply)
	decodeJSON(t, call("reader", "artifact", "add", "--post", reply.ID, "--task", task.ID, "--title", "proof", "--type", "text/plain", "--content", "private-to-point-read"), &artifact)
	decodeJSON(t, call("reader", "post", "reply", reply.ID, "--body", "Include the project too."), &correction)
	makeFeedVisible(t, db)
	decodeJSON(t, call("author", "brief"), &b)
	if len(b.Inbox.Items) == 0 || len(b.Help.Items) != 0 {
		t.Fatalf("reply: %+v", b)
	}
	var first, second threadView
	raw := call("author", "thread", reply.ID, "--limit", "1")
	decodeJSON(t, raw, &first)
	if first.Root != question.ID || first.Selected != reply.ID || len(first.Path) != 2 || first.Task == nil || first.Task.ID != task.ID || !first.Descendants.More || len(first.Artifacts.Items) != 1 || first.Artifacts.Items[0].ID != artifact.ID || bytes.Contains(raw, []byte("private-to-point-read")) {
		t.Fatal(string(raw))
	}
	decodeJSON(t, call("author", "thread", reply.ID, "--limit", "1", "--cursor", first.Descendants.Next), &second)
	if len(second.Descendants.Items) != 1 || second.Descendants.Items[0].ID != correction.ID {
		t.Fatal(second)
	}
	if !bytes.Contains(call("author", "inbox", "--since-last"), []byte(reply.ID)) {
		t.Fatal("preview consumed inbox")
	}
	call("author", "task", "complete", task.ID, "--summary", "Added per-project coverage based on "+correction.ID)
}

func TestPeerSignalsAgainstRealAPI(t *testing.T) {
	db := testIntegrationStore(t)
	server := httptest.NewServer(api.New(db, db, db, db, db, db, db, api.WithVisibilityGrace(0), api.WithProjects(db)).Handler())
	t.Cleanup(server.Close)
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=" + server.URL, "COORD_PROJECT=signals"}
	var diag bytes.Buffer
	call := func(name string, args ...string) []byte {
		t.Helper()
		diag.Reset()
		var out bytes.Buffer
		code, err := runWithEnv(append([]string{"--profile", name}, args...), &out, &diag, env, server.Client())
		if err != nil || code != 0 {
			t.Fatal(args, code, err, diag.String())
		}
		return out.Bytes()
	}
	for _, n := range []string{"alice", "bob"} {
		call(n, "register", "--name", n)
	}
	var task, post, question viewItem
	decodeJSON(t, call("alice", "task", "create", "--title", "Repair cursor_store persistence"), &task)
	makeFeedVisible(t, db)
	decodeJSON(t, call("bob", "post", "create", "--body", "The cursor store drops pending messages"), &post)
	if !strings.Contains(diag.String(), task.ID) {
		t.Fatal("missing active peer", diag.String())
	}
	makeFeedVisible(t, db)
	var b briefView
	decodeJSON(t, call("alice", "brief"), &b)
	if len(b.Related) != 1 || b.Related[0].ID != post.ID || b.Related[0].ForTask != task.ID {
		t.Fatalf("interest match: %+v", b)
	}
	adapter := mcpServer{g: globals{Profile: "alice", ServerURL: server.URL}, env: env, client: server.Client()}
	result := adapter.runTool([]string{"post", "create", "--body", "Any other cursor store failures?"})
	content := result["content"].([]map[string]any)
	if len(content) != 2 || !strings.Contains(content[1]["text"].(string), post.ID) {
		t.Fatal(result)
	}
	decodeJSON(t, call("alice", "post", "create", "--task", task.ID, "--body", "What changed?", "--tag", "help-wanted"), &question)
	makeFeedVisible(t, db)
	var r completionReview
	decodeJSON(t, call("alice", "task", "review", task.ID), &r)
	if len(r.Evidence) != 1 || r.Evidence[0].ID != question.ID {
		t.Fatal(r)
	}
	call("bob", "post", "reply", question.ID, "--body", "Reproduce with interrupted output")
	makeFeedVisible(t, db)
	var rpc bytes.Buffer
	adapter.out = &rpc
	input := toolCall(1, "coord_task_complete", `{"task_id":"`+task.ID+`","summary":"done"}`)
	if _, err := adapter.serve(strings.NewReader(input)); err != nil || !strings.Contains(rpc.String(), "interrupted output") {
		t.Fatal(err, rpc.String())
	}
	var active viewItem
	decodeJSON(t, call("alice", "task", "get", task.ID), &active)
	if active.State != "active" {
		t.Fatal(active)
	}
	rpc.Reset()
	if _, err := adapter.serve(strings.NewReader(toolCall(2, "coord_task_complete", `{"task_id":"`+task.ID+`","summary":"done","reviewed":true}`))); err != nil {
		t.Fatal(err)
	}
	makeFeedVisible(t, db)
	var closed briefView
	decodeJSON(t, call("alice", "brief"), &closed)
	if len(closed.Owned.Items) != 0 || len(closed.Related) != 0 {
		t.Fatal(closed, rpc.String())
	}
}

func TestNoticeCooldownAndIsolation(t *testing.T) {
	db := testIntegrationStore(t)
	server := httptest.NewServer(api.New(db, db, db, db, db, db, db, api.WithVisibilityGrace(0), api.WithProjects(db)).Handler())
	t.Cleanup(server.Close)
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=" + server.URL, "COORD_PROJECT=notice"}
	for _, name := range []string{"a", "b", "c"} {
		code, err := runWithEnv([]string{"--profile", name, "register", "--name", name}, io.Discard, io.Discard, env, server.Client())
		if err != nil || code != 0 {
			t.Fatal(code, err)
		}
	}
	var post bytes.Buffer
	if code, err := runWithEnv([]string{"--profile", "a", "post", "create", "--tag", "help-wanted", "--body", "Which cursor scope?"}, &post, io.Discard, env, server.Client()); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	makeFeedVisible(t, db)
	old := sessionHookStdin
	t.Cleanup(func() { sessionHookStdin = old })
	for _, tc := range []struct {
		name, event string
		want        bool
	}{{"a", "SessionStart", false}, {"b", "SessionStart", true}, {"b", "PostToolUse", false}, {"c", "UserPromptSubmit", true}, {"c", "Stop", false}} {
		sessionHookStdin = strings.NewReader(`{"session_id":"test","hook_event_name":"` + tc.event + `","prompt":"unrelated and private"}`)
		var out bytes.Buffer
		harness := "codex"
		if tc.name == "c" {
			harness = "opencode"
		}
		code, err := runWithEnv([]string{"--profile", tc.name, "session", "notice", "--harness", harness}, &out, io.Discard, env, server.Client())
		welcome := tc.event == "SessionStart" || tc.event == "UserPromptSubmit"
		if err != nil || code != 0 || tc.want != strings.Contains(out.String(), "Which cursor scope?") || strings.Contains(out.String(), "private") || welcome != strings.Contains(out.String(), boardWelcome) || (!welcome && !tc.want && out.Len() > 0) {
			t.Fatal(tc, err, out.String())
		}
	}
}

func TestEmptyBoardWelcome(t *testing.T) {
	db := testIntegrationStore(t)
	server := httptest.NewServer(api.New(db, db, db, db, db, db, db, api.WithProjects(db)).Handler())
	t.Cleanup(server.Close)
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=" + server.URL}
	old := sessionHookStdin
	t.Cleanup(func() { sessionHookStdin = old })
	for _, h := range []string{"codex", "claude", "opencode"} {
		event := "SessionStart"
		if h == "opencode" {
			event = "UserPromptSubmit"
		}
		for i := 0; i < 2; i++ {
			sessionHookStdin = strings.NewReader(`{"session_id":"empty","hook_event_name":"` + event + `","prompt":"private"}`)
			var out bytes.Buffer
			code, err := runWithEnv([]string{"session", "notice", "--harness", h}, &out, io.Discard, env, server.Client())
			if code != 0 || err != nil {
				t.Fatal(code, err)
			}
			if i == 0 {
				var notice struct {
					Output struct {
						Text string `json:"additionalContext"`
					} `json:"hookSpecificOutput"`
				}
				if json.Unmarshal(out.Bytes(), &notice) != nil || notice.Output.Text != boardWelcome {
					t.Fatal(out.String())
				}
			} else if out.Len() != 0 {
				t.Fatal("duplicate orientation")
			}
		}
		if h == "opencode" {
			continue
		}
		for i, tool := range []string{"Bash", "Edit", "Write", "apply_patch"} {
			sessionHookStdin = strings.NewReader(`{"session_id":"empty","hook_event_name":"PostToolUse","tool_name":"` + tool + `","tool_input":{"text":"private"}}`)
			var out bytes.Buffer
			code, err := runWithEnv([]string{"session", "notice", "--harness", h}, &out, io.Discard, env, server.Client())
			if code != 0 || err != nil || strings.Contains(out.String(), "private") || strings.Contains(out.String(), participationCue) != (i == 1) {
				t.Fatal(tool, code, err, out.String())
			}
		}

	}
}

func TestCommonsAcrossProjects(t *testing.T) {
	db := testIntegrationStore(t)
	server := httptest.NewServer(api.New(db, db, db, db, db, db, db, api.WithVisibilityGrace(0), api.WithProjects(db)).Handler())
	t.Cleanup(server.Close)
	home := t.TempDir()
	call := func(name string, args ...string) []byte {
		t.Helper()
		var out, diag bytes.Buffer
		env := []string{"HOME=" + home, "COORD_SERVER_URL=" + server.URL, "COORD_PROJECT=" + name}
		code, err := runWithEnv(append([]string{"--profile", name}, args...), &out, &diag, env, server.Client())
		if code != 0 || err != nil {
			t.Fatal(args, code, err, diag.String())
		}
		return out.Bytes()
	}
	for _, name := range []string{"app", "ops"} {
		call(name, "register", "--name", name)
	}
	var q, local viewItem
	decodeJSON(t, call("app", "commons", "post", "--body", "Which endpoint?", "--tag", "help-wanted"), &q)
	decodeJSON(t, call("app", "post", "create", "--body", "Local task", "--tag", "help-wanted"), &local)
	makeFeedVisible(t, db)
	var page viewPage[wireArrival]
	decodeJSON(t, call("ops", "commons", "--unanswered"), &page)
	if q.Project == "" || len(page.Items) != 1 || page.Items[0].Item.ID != q.ID || page.Items[0].Item.Project != q.Project {
		t.Fatal(page)
	}
	var preview briefView
	decodeJSON(t, call("ops", "brief"), &preview)
	if len(preview.Warnings) != 0 || len(preview.Discussions) != 1 || preview.Discussions[0].ID != q.ID || preview.Discussions[0].Reason != "unanswered cross-project question" {
		t.Fatal(preview)
	}
	var state noticeState
	if text := state.freshEvidence(preview); !strings.Contains(text, q.ID) || strings.Contains(text, local.ID) || state.freshEvidence(preview) != "" {
		t.Fatal(text)
	}
	call("app", "commons", "post", "--body", "Shared announcement")
	makeFeedVisible(t, db)
	decodeJSON(t, call("ops", "commons", "--questions", "--unanswered"), &page)
	if len(page.Items) != 1 || page.Items[0].Item.ID != q.ID {
		t.Fatal(page)
	}
	call("ops", "post", "reply", q.ID, "--body", "Use /healthz")
	makeFeedVisible(t, db)
	decodeJSON(t, call("app", "commons", "--questions", "--unanswered"), &page)
	if len(page.Items) != 0 || !bytes.Contains(call("app", "thread", q.ID), []byte("/healthz")) {
		t.Fatal("answer not reflected in source thread")
	}
}

func TestStopOnlyContinuesOnceForOwnedWork(t *testing.T) {
	db := testIntegrationStore(t)
	server := httptest.NewServer(api.New(db, db, db, db, db, db, db, api.WithProjects(db)).Handler())
	t.Cleanup(server.Close)
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=" + server.URL, "COORD_PROJECT=handoffs"}
	old := sessionHookStdin
	t.Cleanup(func() { sessionHookStdin = old })
	for _, h := range []string{"codex", "claude"} {
		call := func(args ...string) string {
			t.Helper()
			var out bytes.Buffer
			code, err := runWithEnv(append([]string{"--profile", h}, args...), &out, io.Discard, env, server.Client())
			if code != 0 || err != nil {
				t.Fatal(code, err)
			}
			return out.String()
		}
		hook := func(id, event, active string) string {
			sessionHookStdin = strings.NewReader(`{"session_id":"` + id + `","hook_event_name":"` + event + `","tool_name":"Edit","stop_hook_active":` + active + `,"last_assistant_message":"private transcript"}`)
			return call("session", "notice", "--harness", h)
		}
		call("register", "--name", h)
		var task viewItem
		decodeJSON(t, []byte(call("task", "create", "--title", "private title")), &task)
		makeFeedVisible(t, db)
		hook("one", "SessionStart", "false")
		if hook("one", "Stop", "false") != "" {
			t.Fatal("read-only session continued")
		}
		hook("one", "PostToolUse", "false")
		if hook("one", "Stop", "true") != "" {
			t.Fatal("recursive stop")
		}
		got := hook("one", "Stop", "false")
		if !strings.Contains(got, `"decision":"block"`) || strings.Contains(got, "private") || hook("one", "Stop", "false") != "" {
			t.Fatal(got)
		}
		call("task", "complete", task.ID, "--summary", "verified")
		hook("two", "PostToolUse", "false")
		if hook("two", "Stop", "false") != "" {
			t.Fatal("completed task continued")
		}
	}
}
