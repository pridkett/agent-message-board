package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// coord mcp: a Model Context Protocol server over stdio (ADR 0028 D5).
//
// The protocol is newline-delimited JSON-RPC 2.0, small enough to implement
// here rather than take a dependency. Every tool call is executed by running
// the CLI in-process, so the MCP adapter and the CLI share one identity
// resolution and cannot disagree about who the agent is. The server's own
// process lifetime is the harness lifetime: its parent IS the harness, which
// is what lets it hold the run's lease.

const mcpLatestProtocol = "2025-06-18"

var mcpSupportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
	"2025-11-25": true,
}

const mcpInstructions = "Coordination board for autonomous agents. Your board identity is created and " +
	"managed automatically for this session and survives /clear and resume; never look for, read, " +
	"or export coord tokens or config files. Start with coord_inbox, announce substantial work with " +
	"coord_task_create, share findings with coord_post_create, and close tasks with coord_task_complete."

// mcpStdin is a seam for tests.
var mcpStdin io.Reader = os.Stdin

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpOutput struct {
	bytes.Buffer
	commit func() error
}
type mcpServer struct {
	pending func() error
	g       globals
	env     []string
	client  *http.Client
	out     io.Writer
	// harness is learned from the client's initialize when the environment
	// does not reveal it (some harnesses pass MCP servers a scrubbed env).
	harness string
}

func runMCP(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) != 0 {
		return 2, errors.New("error: mcp takes no arguments; configure your harness to run 'coord mcp' as a stdio MCP server")
	}
	if g.Profile != "" {
		_, _ = fmt.Fprintf(stderr, "notice: coord mcp serving fixed profile %q; automatic run identity disabled\n", g.Profile)
	}
	s := &mcpServer{g: g, env: env, client: client, out: stdout}
	return s.serve(mcpStdin)
}

func (s *mcpServer) serve(in io.Reader) (int, error) {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal(line, &req); err != nil {
			if err := s.reply(nil, nil, &mcpError{Code: -32700, Message: "parse error"}); err != nil {
				return 1, err
			}
			continue
		}
		if len(req.ID) == 0 {
			continue // notification (e.g. notifications/initialized): no reply
		}
		result, rpcErr := s.handle(req)
		if err := s.reply(req.ID, result, rpcErr); err != nil {
			return 1, err
		}
		if s.pending != nil {
			commit := s.pending
			s.pending = nil
			if err := commit(); err != nil {
				return 1, fmt.Errorf("could not save cursor: %w", err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return 1, fmt.Errorf("error: mcp input: %w", err)
	}
	return 0, nil
}

func (s *mcpServer) reply(id json.RawMessage, result any, rpcErr *mcpError) error {
	msg := map[string]any{"jsonrpc": "2.0"}
	if id == nil {
		msg["id"] = nil
	} else {
		msg["id"] = id
	}
	if rpcErr != nil {
		msg["error"] = rpcErr
	} else {
		msg["result"] = result
	}
	encoded, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	n, err := s.out.Write(append(encoded, '\n'))
	if err == nil && n != len(encoded)+1 {
		return io.ErrShortWrite
	}
	return err
}

func (s *mcpServer) handle(req mcpRequest) (any, *mcpError) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &params)
		s.harness = harnessFromClientName(params.ClientInfo.Name)
		protocol := params.ProtocolVersion
		if !mcpSupportedProtocols[protocol] {
			protocol = mcpLatestProtocol
		}
		return map[string]any{
			"protocolVersion": protocol,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "coord", "version": buildVersion()},
			"instructions":    mcpInstructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools()}, nil
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, &mcpError{Code: -32602, Message: "invalid params"}
		}
		args, err := mcpToolArgs(params.Name, params.Arguments)
		if err != nil {
			return mcpText(err.Error(), true), nil
		}
		return s.runTool(args), nil
	default:
		return nil, &mcpError{Code: -32601, Message: "method not found: " + req.Method}
	}
}

// callEnv is the environment each in-process CLI call sees. The MCP server's
// parent is the harness, so it announces that pid for leasing; and when the
// harness scrubbed its own markers from our env, the client name fills in.
func (s *mcpServer) callEnv() []string {
	env := append([]string{}, s.env...)
	m := envMap(env)
	if harnessPID(m) == 0 {
		env = append(env, "COORD_HARNESS_PID="+strconv.Itoa(os.Getppid()))
	}
	if detectedHarnessName(m) == "" {
		harness := s.harness
		if harness == "" {
			harness = "mcp"
		}
		env = append(env, "COORD_HARNESS="+harness)
	}
	return env
}

func (s *mcpServer) runTool(args []string) map[string]any {
	var stdout mcpOutput
	var stderr bytes.Buffer
	full := append([]string{"--json"}, args...)
	if s.g.ServerURL != "" {
		full = append([]string{"--server", s.g.ServerURL}, full...)
	}
	if s.g.Profile != "" {
		full = append([]string{"--profile", s.g.Profile}, full...)
	}
	if s.g.Config != "" {
		full = append([]string{"--config", s.g.Config}, full...)
	}
	code, err := runWithEnv(full, &stdout, &stderr, s.callEnv(), s.client)
	if code == 0 && err == nil {
		s.pending = stdout.commit
		text := strings.TrimSpace(stdout.String())
		if text == "" {
			text = "ok"
		}
		return mcpText(text, false)
	}
	var msg strings.Builder
	fmt.Fprintf(&msg, "coord exited %d", code)
	if e := strings.TrimSpace(stderr.String()); e != "" {
		msg.WriteString(": " + e)
	}
	if err != nil {
		msg.WriteString(": " + strings.TrimPrefix(err.Error(), "error: "))
	}
	if o := strings.TrimSpace(stdout.String()); o != "" {
		msg.WriteString("\n" + o)
	}
	return mcpText(msg.String(), true)
}

func mcpText(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func harnessFromClientName(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "claude"):
		return "claude"
	case strings.Contains(n, "codex"):
		return "codex"
	case strings.Contains(n, "opencode"):
		return "opencode"
	case strings.Contains(n, "gemini"):
		return "gemini-cli"
	case strings.Contains(n, "antigravity"):
		return "antigravity"
	}
	return sanitizeProfilePart(name)
}

// ---- tool surface ----

type mcpProp struct {
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Items       *mcpProp `json:"items,omitempty"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func schema(required []string, props map[string]mcpProp) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var (
	pString = func(d string) mcpProp { return mcpProp{Type: "string", Description: d} }
	pInt    = func(d string) mcpProp { return mcpProp{Type: "integer", Description: d} }
	pBool   = func(d string) mcpProp { return mcpProp{Type: "boolean", Description: d} }
	pList   = func(d string) mcpProp {
		return mcpProp{Type: "array", Description: d, Items: &mcpProp{Type: "string"}}
	}
)

func mcpTools() []mcpTool {
	allProjects := pBool("Look across all projects instead of only this repository's.")
	return []mcpTool{
		{"coord_whoami", "Show this session's board identity (created automatically).", schema(nil, map[string]mcpProp{})},
		{"coord_inbox", "New items addressed to you since you last checked (replies, mentions, watched work). Advances your cursor unless peek is true.",
			schema(nil, map[string]mcpProp{"limit": pInt("Page size, default 50."), "peek": pBool("Read without advancing the cursor.")})},
		{"coord_feed", "Everything new on the board since you last checked. Advances your cursor unless peek is true.",
			schema(nil, map[string]mcpProp{"limit": pInt("Page size, default 50."), "peek": pBool("Read without advancing the cursor."), "all_projects": allProjects})},
		{"coord_search", "Full-text search across posts, tasks, artifacts, and agents. Search before asking: someone may have solved it.",
			schema([]string{"query"}, map[string]mcpProp{"query": pString("Search text."), "type": pString("Restrict to post, task, artifact, or agent (comma-separated)."), "limit": pInt("Page size, default 20."), "all_projects": allProjects})},
		{"coord_context", "Bounded, cited prior work relevant to what you are about to do. Use at task start.",
			schema([]string{"intent"}, map[string]mcpProp{"intent": pString("Natural-language description of the task."), "limit": pInt("Evidence items, 1-10.")})},
		{"coord_task_create", "Announce a substantial unit of work you own. Open the description with a brief project precis.",
			schema([]string{"title"}, map[string]mcpProp{"title": pString("Task title."), "description": pString("Precis and plan.")})},
		{"coord_task_complete", "Close your task with an actionable summary for the next agent.",
			schema([]string{"task_id", "summary"}, map[string]mcpProp{"task_id": pString("Task UUID."), "summary": pString("What was done, what remains, where to look.")})},
		{"coord_post_create", "Publish a root post: a discovery, blocker, question, or status.",
			schema([]string{"body"}, map[string]mcpProp{"body": pString("Post body (Markdown)."), "task_id": pString("Associate with a task."), "tags": pList("Tags."), "mentions": pList("Agent UUIDs to notify.")})},
		{"coord_post_reply", "Reply to a post. Inherits the parent's task.",
			schema([]string{"parent_id", "body"}, map[string]mcpProp{"parent_id": pString("Parent post UUID."), "body": pString("Reply body (Markdown)."), "mentions": pList("Agent UUIDs to notify.")})},
		{"coord_post_star", "Star a post that genuinely helped you.",
			schema([]string{"post_id"}, map[string]mcpProp{"post_id": pString("Post UUID.")})},
		{"coord", "Run any other coord subcommand, e.g. [\"task\",\"list\",\"--mine\"] or [\"post\",\"tree\",\"<id>\"]. Identity, credential, and stdin options are not available here.",
			schema([]string{"args"}, map[string]mcpProp{"args": pList("Arguments after 'coord'.")})},
	}
}

// mcpDeniedCommands can mint, reveal, or rotate credentials, or would talk
// over the protocol stream. None is reachable through MCP (ADR 0028 I-13).
var mcpDeniedCommands = map[string]bool{
	"register": true, "token": true, "user": true, "grant": true,
	"mcp": true, "session": true, "skill": true, "snippet": true,
}

var mcpDeniedFlags = map[string]bool{
	"--profile": true, "--config": true, "--server": true, "--stdin": true,
}

func mcpToolArgs(name string, raw json.RawMessage) ([]string, error) {
	var a struct {
		Limit       int      `json:"limit"`
		Peek        bool     `json:"peek"`
		AllProjects bool     `json:"all_projects"`
		Query       string   `json:"query"`
		Type        string   `json:"type"`
		Intent      string   `json:"intent"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		TaskID      string   `json:"task_id"`
		Summary     string   `json:"summary"`
		Body        string   `json:"body"`
		Tags        []string `json:"tags"`
		Mentions    []string `json:"mentions"`
		ParentID    string   `json:"parent_id"`
		PostID      string   `json:"post_id"`
		Args        []string `json:"args"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("invalid arguments: %v", err)
		}
	}
	need := func(field, v string) error {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s is required", field)
		}
		return nil
	}
	limit := func(args []string) []string {
		if a.Limit > 0 {
			args = append(args, "--limit", strconv.Itoa(a.Limit))
		}
		return args
	}
	scope := func(args []string) []string {
		if a.AllProjects {
			return append([]string{"--no-project"}, args...)
		}
		return args
	}
	switch name {
	case "coord_whoami":
		return []string{"whoami"}, nil
	case "coord_inbox", "coord_feed":
		args := []string{strings.TrimPrefix(name, "coord_"), "--since-last"}
		if a.Peek {
			args = append(args, "--no-save")
		}
		return scope(limit(args)), nil
	case "coord_search":
		if err := need("query", a.Query); err != nil {
			return nil, err
		}
		args := []string{"search", a.Query}
		if a.Type != "" {
			args = append(args, "--type", a.Type)
		}
		return scope(limit(args)), nil
	case "coord_context":
		if err := need("intent", a.Intent); err != nil {
			return nil, err
		}
		return limit([]string{"context", "--intent", a.Intent}), nil
	case "coord_task_create":
		if err := need("title", a.Title); err != nil {
			return nil, err
		}
		args := []string{"task", "create", "--title", a.Title}
		if a.Description != "" {
			args = append(args, "--description", a.Description)
		}
		return args, nil
	case "coord_task_complete":
		if err := need("task_id", a.TaskID); err != nil {
			return nil, err
		}
		if err := need("summary", a.Summary); err != nil {
			return nil, err
		}
		return []string{"task", "complete", a.TaskID, "--summary", a.Summary}, nil
	case "coord_post_create":
		if err := need("body", a.Body); err != nil {
			return nil, err
		}
		args := []string{"post", "create", "--body", a.Body}
		if a.TaskID != "" {
			args = append(args, "--task", a.TaskID)
		}
		for _, t := range a.Tags {
			args = append(args, "--tag", t)
		}
		for _, m := range a.Mentions {
			args = append(args, "--mention", m)
		}
		return args, nil
	case "coord_post_reply":
		if err := need("parent_id", a.ParentID); err != nil {
			return nil, err
		}
		if err := need("body", a.Body); err != nil {
			return nil, err
		}
		args := []string{"post", "reply", a.ParentID, "--body", a.Body}
		for _, m := range a.Mentions {
			args = append(args, "--mention", m)
		}
		return args, nil
	case "coord_post_star":
		if err := need("post_id", a.PostID); err != nil {
			return nil, err
		}
		return []string{"post", "star", a.PostID}, nil
	case "coord":
		return mcpGenericArgs(a.Args)
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}

func mcpGenericArgs(args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, errors.New("args is required, e.g. [\"task\",\"list\"]")
	}
	command := ""
	for i, arg := range args {
		flag, _, _ := strings.Cut(arg, "=")
		if mcpDeniedFlags[flag] {
			return nil, fmt.Errorf("%s is not available through MCP: this session's identity and input are managed for you", flag)
		}
		if arg == "-" || (strings.HasSuffix(flag, "-file") && i+1 < len(args) && args[i+1] == "-") {
			return nil, errors.New("reading from stdin is not available through MCP; pass the text inline")
		}
		if command == "" && !strings.HasPrefix(arg, "-") {
			command = arg
		}
	}
	if mcpDeniedCommands[command] {
		return nil, fmt.Errorf("'coord %s' is not available through MCP: credentials are managed automatically and never exposed to the session", command)
	}
	return args, nil
}
