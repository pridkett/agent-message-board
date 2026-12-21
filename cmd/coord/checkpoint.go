package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ADR 0029 partitions local positions. The wire cursor stays opaque.
type cursorScope struct {
	Board   string   `json:"board"`
	Profile string   `json:"profile"`
	Agent   string   `json:"agent_id,omitempty"`
	Stream  string   `json:"stream"`
	Project string   `json:"project_id,omitempty"`
	Types   []string `json:"types,omitempty"`
	key     string
}

type scopedCursor struct {
	cursorScope
	cursorSlot
}

func streamScope(rc resolvedConfig, stream string, q url.Values) cursorScope {
	types := slices.Clone(q["type"])
	slices.Sort(types)
	s := cursorScope{Board: boardOrigin(rc.Profile.ServerURL), Profile: stateProfileName(rc.Globals, rc.Config, rc.Env), Agent: rc.Profile.AgentID, Stream: stream, Project: q.Get("project"), Types: slices.Compact(types)}
	// Keep base paths and fallback credentials out of diagnostic output.
	identity := ""
	if rc.Env["COORD_TOKEN"] != "" && rc.Env["COORD_AGENT_ID"] == "" {
		s.Agent = ""
		identity = rc.Env["COORD_TOKEN"]
	}
	key, _ := json.Marshal([]any{s, strings.TrimRight(rc.Profile.ServerURL, "/"), identity})
	s.key = fmt.Sprintf("%x", sha256.Sum256(key))
	return s
}

func (s cursorScope) resume(path string, q url.Values) error {
	state, err := readCursorState(path)
	if err != nil {
		return err
	}
	if slot, ok := state.Scopes[s.key]; ok {
		q.Set("cursor", slot.Cursor)
	}
	return nil
}

func (s cursorScope) save(path, next string) error {
	return withFileLock(path, func() error {
		state, err := readCursorState(path)
		if err != nil {
			return err
		}
		state.Version = 2
		if state.Scopes == nil {
			state.Scopes = map[string]scopedCursor{}
		}
		state.Scopes[s.key] = scopedCursor{s, cursorSlot{Cursor: next, SavedAt: time.Now().UTC().Format(time.RFC3339Nano)}}
		return writeJSONFile(path, state, 0600)
	})
}
