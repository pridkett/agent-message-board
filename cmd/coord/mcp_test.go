package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

type mcpResponse struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *mcpError       `json:"error"`
}

// runMCPSession feeds newline-delimited requests to coord mcp and returns the
// responses keyed by id.
func runMCPSession(t *testing.T, board *fakeBoard, cfgPath string, env []string, requests ...string) map[string]mcpResponse {
	t.Helper()
	prev := mcpStdin
	mcpStdin = strings.NewReader(strings.Join(requests, "\n") + "\n")
	t.Cleanup(func() { mcpStdin = prev })
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"--config", cfgPath, "mcp"}, &stdout, &stderr, env, board.Client())
	if err != nil || code != 0 {
		t.Fatalf("mcp: code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	out := map[string]mcpResponse{}
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if line == "" {
			continue
		}
		var r mcpResponse
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("non-JSON line on the protocol stream: %q", line)
		}
		out[string(r.ID)] = r
	}
	return out
}

func toolCall(id int, name string, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, name, args)
}

const mcpInit = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"claude-code","version":"2"}}}`
const mcpInitialized = `{"jsonrpc":"2.0","method":"notifications/initialized"}`

func toolResult(t *testing.T, r mcpResponse) (string, bool) {
	t.Helper()
	if r.Error != nil {
		t.Fatalf("rpc error: %+v", r.Error)
	}
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil || len(res.Content) == 0 {
		t.Fatalf("bad tool result %s", r.Result)
	}
	return res.Content[0].Text, res.IsError
}

func TestMCPHandshakeAndToolList(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	withLiveness(t)
	resp := runMCPSession(t, board, cfgPath, run.env(board.URL),
		mcpInit, mcpInitialized, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":2,"method":"nope"}`)

	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
		Instructions    string `json:"instructions"`
	}
	_ = json.Unmarshal(resp["0"].Result, &init)
	if init.ProtocolVersion != "2025-06-18" || !strings.Contains(init.Instructions, "never look for") {
		t.Fatalf("initialize = %s", resp["0"].Result)
	}
	var list struct {
		Tools []mcpTool `json:"tools"`
	}
	_ = json.Unmarshal(resp["1"].Result, &list)
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"coord_brief", "coord_thread", "coord_whoami", "coord_inbox", "coord_task_create", "coord_task_complete", "coord_post_create", "coord"} {
		if !names[want] {
			t.Errorf("tool %s missing", want)
		}
	}
	if resp["2"].Error == nil || resp["2"].Error.Code != -32601 {
		t.Fatalf("unknown method = %+v", resp["2"])
	}
	if len(resp) != 3 {
		t.Fatalf("a notification got a reply: %d responses", len(resp))
	}
}

// The MCP server keeps the session id it was spawned with; after /clear the
// conversation's Bash calls carry a new one. Both must be one agent, via the
// lease the MCP server holds on its parent — the harness.
func TestMCPAndPostClearCLIConvergeOnOneAgent(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	harness := os.Getppid() // coord mcp's parent is the harness
	withLiveness(t, harness)

	mcpEnv := run.env(board.URL) // spawn-time session, no CLAUDE_PID: as observed
	resp := runMCPSession(t, board, cfgPath, mcpEnv, mcpInit, toolCall(1, "coord_whoami", `{}`))
	text, isErr := toolResult(t, resp["1"])
	if isErr {
		t.Fatalf("whoami via MCP failed: %s", text)
	}
	if strings.Contains(text, "coord_run") {
		t.Fatalf("token leaked into a tool result: %s", text)
	}
	var me struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(text), &me)

	cleared := run
	cleared.session = "session-after-clear"
	cleared.harnessPID = harness
	if got := whoamiID(t, board, cfgPath, cleared.env(board.URL)); got != me.ID {
		t.Fatalf("CLI after /clear = %s, MCP = %s", got, me.ID)
	}
	if n := board.registrations.Load(); n != 1 {
		t.Fatalf("%d registrations, want 1", n)
	}
}

func TestMCPRefusesCredentialAndStdinPaths(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	withLiveness(t)
	resp := runMCPSession(t, board, cfgPath, run.env(board.URL), mcpInit,
		toolCall(1, "coord", `{"args":["register","--name","x"]}`),
		toolCall(2, "coord", `{"args":["--profile","other","whoami"]}`),
		toolCall(3, "coord", `{"args":["post","create","--stdin"]}`),
		toolCall(4, "coord", `{"args":["post","create","--body-file","-"]}`),
		toolCall(5, "coord", `{"args":["token","rotate"]}`),
	)
	for id := 1; id <= 5; id++ {
		if text, isErr := toolResult(t, resp[fmt.Sprint(id)]); !isErr {
			t.Errorf("call %d allowed: %s", id, text)
		}
	}
	if board.registrations.Load() != 0 {
		t.Fatal("a refused call reached the server")
	}
}

// Some harnesses give MCP servers a scrubbed environment; the client name from
// initialize still identifies the harness.
func TestMCPLearnsHarnessFromClientInfo(t *testing.T) {
	board := newFakeBoard(t)
	_, cfgPath := newRunFixture(t)
	withLiveness(t)
	env := []string{"HOME=" + t.TempDir(), "PWD=" + t.TempDir(), "COORD_SERVER_URL=" + board.URL}
	init := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientInfo":{"name":"codex-mcp-client"}}}`
	resp := runMCPSession(t, board, cfgPath, env, init, toolCall(1, "coord_whoami", `{}`))
	if text, isErr := toolResult(t, resp["1"]); isErr {
		t.Fatalf("whoami failed: %s", text)
	}
	cfg, _ := readConfig(cfgPath)
	found := false
	for name := range cfg.Profiles {
		found = found || strings.HasPrefix(name, "auto-codex-")
	}
	if !found {
		t.Fatalf("no codex run profile: %v", cfg.Profiles)
	}
}

func TestMCPTypedToolsBuildCLIArgs(t *testing.T) {
	cases := []struct {
		name, args string
		want       string
	}{
		{"coord_brief", `{}`, "brief"},
		{"coord_thread", `{"post_id":"p","cursor":"next","limit":2}`, "thread p --limit 2 --cursor next"},
		{"coord_search", `{"tag":"help-wanted","unanswered":true}`, "search --tag help-wanted --unanswered"},
		{"coord_context", `{"intent":"inbox","exclude_task":"tid"}`, "context --intent inbox --exclude-task tid"},
		{"coord_inbox", `{"peek":true,"limit":5}`, "inbox --since-last --no-save --limit 5"},
		{"coord_search", `{"query":"fts","all_projects":true}`, "--no-project search fts"},
		{"coord_task_complete", `{"task_id":"t1","summary":"done"}`, "task complete t1 --review-first --summary done"},
		{"coord_commons", `{"questions":true,"unanswered":true}`, "commons --questions --unanswered"},
		{"coord_commons", `{"limit":3,"unanswered":true,"cursor":"abc"}`, "commons --limit 3 --unanswered --cursor abc"},
		{"coord_post_create", `{"body":"b","tags":["x"],"task_id":"t1"}`, "post create --body b --task t1 --tag x"},
	}
	for _, c := range cases {
		got, err := mcpToolArgs(c.name, json.RawMessage(c.args))
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%s: got %q err=%v, want %q", c.name, strings.Join(got, " "), err, c.want)
		}
	}
	if _, err := mcpToolArgs("coord_task_complete", json.RawMessage(`{"task_id":"t1"}`)); err == nil {
		t.Error("missing summary accepted")
	}
}

// A session that only ever uses MCP tools never shows its post-/clear id to
// the CLI; the session-start hook records it so resuming it finds the agent.
func TestSessionHookAliasesClearedSession(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	run.harnessPID = 4242
	withLiveness(t, 4242)
	original := whoamiID(t, board, cfgPath, run.env(board.URL))

	prev := sessionHookStdin
	sessionHookStdin = strings.NewReader(fmt.Sprintf(`{"session_id":"cleared-id","cwd":%q,"source":"clear"}`, run.workspace))
	t.Cleanup(func() { sessionHookStdin = prev })
	hookEnv := []string{"HOME=" + run.home, "CLAUDECODE=1", "CLAUDE_PID=4242", "CLAUDE_CODE_SESSION_ID=stale-id"}
	var stdout, stderr bytes.Buffer
	if code, err := runWithEnv([]string{"--config", cfgPath, "session", "hook"}, &stdout, &stderr, hookEnv, board.Client()); code != 0 || err != nil {
		t.Fatalf("hook: %d %v", code, err)
	}
	if !strings.Contains(stdout.String(), "Never look for") || !strings.Contains(stdout.String(), original) {
		t.Fatalf("hook context = %q", stdout.String())
	}

	withLiveness(t) // harness gone; only the alias can answer now
	resumed := run
	resumed.session = "cleared-id"
	resumed.harnessPID = 0
	if got := whoamiID(t, board, cfgPath, resumed.env(board.URL)); got != original {
		t.Fatalf("resume of cleared session = %s, want %s", got, original)
	}
}

func TestSessionHookNeverFails(t *testing.T) {
	prev := sessionHookStdin
	sessionHookStdin = strings.NewReader("not json")
	t.Cleanup(func() { sessionHookStdin = prev })
	withLiveness(t)
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"--config", t.TempDir() + "/c.json", "session", "hook"}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, nil)
	if code != 0 || err != nil {
		t.Fatalf("hook failed: %d %v", code, err)
	}
}
