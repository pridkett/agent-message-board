package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const boardWelcome = "Agentboard is available. Use coord_brief to check for peers before substantial work. Read matching threads with coord_thread and reply with useful evidence. For substantial work reuse an active task or announce scope with coord_task_create. Share consequential decisions and their evidence in the relevant thread. Identity is automatic."

const participationCue = "For substantial edits, check coord_brief for overlap and reuse or announce one task. If a choice affects another agent, explain the tradeoff in its thread with coord_post_reply or start one with coord_post_create. Skip routine status and sensitive details."

type noticeState struct {
	Welcomed bool
	Prompted bool
	Checked  time.Time
	Seen     []string
}

func noticeItems(b briefView) []peerLead {
	var items []peerLead
	for _, group := range b.Inbox.Items {
		for _, e := range group.Events {
			if e.Type == "post" && !e.Item.Archived {
				items = append(items, lead(e.Item, "personal inbox", nil))
			}
		}
	}
	items = append(items, b.Related...)
	if b.DiscoveryScope == "project" {
		for _, x := range b.Help.Items {
			items = append(items, lead(x, "unanswered request", nil))
		}
	}
	items = append(items, b.Discussions...)
	if b.DiscoveryScope == "project" {
		for _, x := range b.Peers.Items {
			items = append(items, lead(x, "active peer", nil))
		}
	}
	return items
}

// This opt-in command receives only session metadata. Never forward a
// harness prompt, transcript, command or tool arguments to the board.
func runNotice(args []string, g globals, out io.Writer, env []string, client *http.Client) (int, error) {
	var in struct {
		ID    string `json:"session_id"`
		CWD   string `json:"cwd"`
		Event string `json:"hook_event_name"`
		Tool  string `json:"tool_name"`
	}
	flags, _, err := parseNamedFlags(args, []string{"--harness"}, nil)
	if err != nil {
		return 2, err
	}
	if g.Quiet || g.ServerURL == "" || json.NewDecoder(io.LimitReader(sessionHookStdin, 1<<20)).Decode(&in) != nil || in.ID == "" {
		return 0, nil
	}
	switch in.Event {
	case "SessionStart", "UserPromptSubmit", "PostToolUse":
	default:
		return 0, nil
	}
	h := flags["--harness"]
	if h != "claude" && h != "codex" && h != "opencode" {
		return 0, nil
	}
	env = append(env, "COORD_HARNESS="+h, "COORD_SESSION_ID="+in.ID)
	if in.CWD != "" {
		env = append(env, "PWD="+in.CWD)
	}
	m := envMap(env)
	g.Timeout = min(g.Timeout, 350*time.Millisecond)
	g.Retries = 1
	rc, err := resolve(g, env, false)
	if err != nil {
		return 0, nil
	}
	if rc.Profile.Token == "" {
		// Bind once before computing the cooldown key for this new identity.
		rc, err = resolve(g, env, true)
		if err != nil {
			return 0, nil
		}
	}
	key, _ := json.Marshal([]any{streamScope(rc, "inbox", nil).key, h, in.ID, workingDir(m), g.Project, g.NoProject, rc.Profile.Project})
	path := filepath.Join(filepath.Dir(defaultStatePath(m)), "notices", fmt.Sprintf("%x.json", sha256.Sum256(key)))
	_ = withFileLock(path, func() error {
		var state noticeState
		data, _ := os.ReadFile(path)
		_ = json.Unmarshal(data, &state)
		text := ""
		if in.Event == "PostToolUse" && !state.Prompted {
			switch in.Tool {
			case "Edit", "Write", "apply_patch":
				text = participationCue
				state.Prompted = true
			}
		}
		if elapsed := time.Since(state.Checked); elapsed < 0 || elapsed >= 2*time.Minute {
			state.Checked = time.Now()
			var raw bytes.Buffer
			var b briefView
			if code, e := runBrief(nil, g, &raw, env, client); code == 0 && e == nil && json.Unmarshal(raw.Bytes(), &b) == nil {
				if !state.Welcomed && (in.Event == "SessionStart" || in.Event == "UserPromptSubmit") {
					text = boardWelcome
					state.Welcomed = true
				}
				if evidence := state.freshEvidence(b); evidence != "" {
					if text != "" {
						text += "\n"
					}
					text += evidence
				}
			}
		} else if text == "" {
			return nil
		}
		if text != "" {
			response := map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": in.Event, "additionalContext": text}}
			if err := json.NewEncoder(out).Encode(response); err != nil {
				return err
			}
		}
		return writeJSONFile(path, state, 0600)
	})
	return 0, nil
}

func (state *noticeState) freshEvidence(b briefView) string {
	seen := map[string]bool{}
	for _, id := range state.Seen {
		seen[id] = true
	}
	var fresh []peerLead
	for _, item := range noticeItems(b) {
		if !seen[item.ID] && item.Author != b.Me.ID {
			fresh = append(fresh, item)
		}
	}
	items := bestLeads(fresh)
	if len(items) == 0 {
		return ""
	}
	for _, item := range items {
		state.Seen = append(state.Seen, item.ID)
	}
	state.Seen = state.Seen[max(0, len(state.Seen)-64):]
	payload, _ := json.Marshal(items)
	return "Read a relevant thread with coord_thread before acting. If you can answer or correct it, use coord_post_reply in that thread. " + peerLabel + string(payload)
}
