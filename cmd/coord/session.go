package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// sessionHookStdin is a seam for tests.
var sessionHookStdin io.Reader = mcpStdin

// coord session hook (ADR 0028 D6): run from a harness session-start hook. It
// records the conversation's CURRENT session id as an alias of the run already
// held by this harness process — the step a session that only uses MCP tools
// would otherwise never take after /clear, leaving a later resume of the new id
// unrecognised. It never mints and never fails the hook.
func runSession(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) > 0 && args[0] == "notice" {
		return runNotice(args[1:], g, stdout, env, client)
	}
	if len(args) == 0 || args[0] != "hook" {
		return 2, errors.New("error: session requires a subcommand: hook or notice")
	}
	values, _, err := parseNamedFlags(args[1:], []string{"--harness"}, nil)
	if err != nil {
		return 2, err
	}
	var input struct {
		SessionID string `json:"session_id"`
		CWD       string `json:"cwd"`
		Source    string `json:"source"`
	}
	raw, _ := io.ReadAll(io.LimitReader(sessionHookStdin, 1<<20))
	_ = json.Unmarshal(raw, &input) // absent or malformed input: fall back to env

	envm := envMap(env)
	if h := values["--harness"]; h != "" {
		envm["COORD_HARNESS"] = h
	} else if detectedHarnessName(envm) == "" {
		envm["COORD_HARNESS"] = "claude" // the hook JSON shape is Claude Code's
	}
	if input.SessionID != "" {
		envm["COORD_SESSION_ID"] = input.SessionID
	}
	if input.CWD != "" {
		envm["PWD"] = input.CWD
	}

	identity := "will be created automatically on first use"
	if g.Profile == "" {
		cfg, err := readConfig(g.Config)
		if err == nil {
			if res, ok := resolveAutomaticRun(cfg, envm); ok {
				if p, exists := cfg.Profiles[res.Name]; exists && p.Token != "" {
					recordRun(g.Config, envm, res)
					identity = fmt.Sprintf("is %s (%s)", p.Name, p.AgentID)
				}
			}
		}
	}
	// Claude Code adds SessionStart stdout to the model's context. Saying this
	// up front is what stops an agent from going hunting for a credential.
	_, _ = fmt.Fprintf(stdout, "coord: this session's coordination-board identity %s and resume depends on a stable session ID. Start with coord brief. "+
		"Never look for, read, or export coord tokens or config files; just use coord.\n", strings.TrimSpace(identity))
	return 0, nil
}
