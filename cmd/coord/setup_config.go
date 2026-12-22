package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tailscale/hujson"
)

//go:embed embedded/notice.mjs
var openCodePlugin []byte

func (s agentSetup) plugin() []byte {
	argv, _ := json.Marshal([]string{s.Binary, "--server", s.Server, "session", "notice", "--harness", "opencode"})
	return bytes.Replace(openCodePlugin, []byte("__COORD_ARGV__"), argv, 1)
}

func (s agentSetup) codexEntry() map[string]any {
	return map[string]any{
		"command":  s.Binary,
		"args":     []any{"--server", s.Server, "mcp"},
		"env_vars": []any{"CODEX_THREAD_ID"},
		"env":      map[string]any{"COORD_HARNESS": "codex"},
	}
}

func (s agentSetup) codexBlock() []byte {
	var b bytes.Buffer
	b.WriteString("# Managed by coord setup\n[mcp_servers.coord]\n")
	// Only scalar strings, string arrays and an inline environment table.
	_ = toml.NewEncoder(&b).SetTablesInline(true).Encode(s.codexEntry())
	return b.Bytes()
}

func (s agentSetup) codexConfig(b []byte, prev agentSetup) ([]byte, error) {
	type config struct {
		Servers map[string]any `toml:"mcp_servers"`
	}
	var cfg config
	if toml.Unmarshal(b, &cfg) != nil {
		return nil, errors.New("invalid Codex TOML")
	}
	want := s.codexBlock()
	if entry, ok := cfg.Servers["coord"]; ok {
		if reflect.DeepEqual(entry, s.codexEntry()) {
			return b, nil
		}
		if prev.Binary == "" || !reflect.DeepEqual(entry, prev.codexEntry()) || !bytes.Contains(b, prev.codexBlock()) {
			return nil, errLocalEdits
		}
		b = bytes.Replace(b, prev.codexBlock(), want, 1)
	} else {
		if len(b) > 0 {
			b = append(b, '\n', '\n')
		}
		b = append(b, want...)
	}
	var check config
	if toml.Unmarshal(b, &check) != nil || !reflect.DeepEqual(check.Servers["coord"], s.codexEntry()) {
		return nil, errors.New("cannot merge Codex MCP table")
	}
	return b, nil
}

func (s agentSetup) mcpEntry(a string) map[string]any {
	args := []string{"--server", s.Server, "mcp"}
	if a == "opencode" {
		return map[string]any{"type": "local", "command": append([]string{s.Binary}, args...), "enabled": true, "environment": map[string]string{"COORD_HARNESS": a}}
	}
	env := map[string]string{"COORD_HARNESS": a}
	entry := map[string]any{"type": "stdio", "command": s.Binary, "args": args, "env": env}
	if a == "jimbo" {
		env["HOME"] = "${HOME}"
		entry["cwd"] = "${PWD}"
	}
	return entry
}

func (s agentSetup) jsonMCP(a string, prev agentSetup) setupEdit {
	key := "/mcpServers"
	if a == "opencode" {
		key = "/mcp"
	}
	return editSettings(key, a == "opencode", func(doc *hujson.Value) error {
		path := key + "/coord"
		if old := doc.Find(path); old != nil {
			if sameSetting(old, s.mcpEntry(a)) {
				return nil
			}
			if prev.Binary == "" || !sameSetting(old, prev.mcpEntry(a)) {
				return errLocalEdits
			}
		}
		return setSetting(doc, path, s.mcpEntry(a))
	})
}

func (s agentSetup) noticeCommand(a string) string {
	quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'" }
	return quote(s.Binary) + " --server " + quote(s.Server) + " session notice --harness " + a
}

func (s agentSetup) hookConfig(a string, prev agentSetup) setupEdit {
	return editSettings("/hooks", false, func(doc *hujson.Value) error {
		for _, event := range []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "Stop"} {
			path := "/hooks/" + event
			if doc.Find(path) == nil {
				if err := setSetting(doc, path, []any{}); err != nil {
					return err
				}
			}
			group := func(cmd string) map[string]any {
				v := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd, "timeout": 5}}}
				if event == "PostToolUse" {
					v["matcher"] = "^(Edit|Write|Bash|apply_patch|exec_command|shell_command)$"
				}
				return v
			}
			want := group(s.noticeCommand(a))
			target := path + "/-"
			found := false
			list, ok := doc.Find(path).Value.(*hujson.Array)
			if !ok {
				return errors.New("expected a hook array")
			}
			for i := range list.Elements {
				value := &list.Elements[i]
				if sameSetting(value, want) || sameSetting(value, group(prev.noticeCommand(a))) || sameSetting(value, group("coord session notice --harness "+a)) {
					if target != path+"/-" {
						return errors.New("duplicate coord notices")
					}
					target = fmt.Sprintf("%s/%d", path, i)
					found = sameSetting(value, want)
				} else if bytes.Contains(value.Pack(), []byte("session notice --harness "+a)) {
					return errLocalEdits
				}
			}
			if !found {
				if err := setSetting(doc, target, want); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// Patch only the owned keys. In particular, never decode and reserialize
// the rest of Claude's state or strip comments from OpenCode settings.
func editSettings(key string, comments bool, edit func(*hujson.Value) error) setupEdit {
	return func(b []byte) ([]byte, error) {
		newFile := len(b) == 0
		if newFile {
			b = []byte("{\n}\n")
		}
		doc, err := hujson.Parse(b)
		if err != nil || (!comments && !doc.IsStandard()) {
			return nil, errors.New("invalid agent JSON settings")
		}
		if doc.Find(key) == nil {
			if err = setSetting(&doc, key, map[string]any{}); err != nil {
				return nil, err
			}
		}
		if err = edit(&doc); err != nil {
			return nil, err
		}
		if newFile {
			doc.Format()
		}
		return doc.Pack(), nil
	}
}

func sameSetting(v *hujson.Value, want any) bool {
	c := v.Clone()
	c.Standardize()
	b, _ := json.Marshal(want)
	var actual, expected any
	return json.Unmarshal(c.Pack(), &actual) == nil && json.Unmarshal(b, &expected) == nil && reflect.DeepEqual(actual, expected)
}

func setSetting(doc *hujson.Value, path string, value any) error {
	op := "add"
	if doc.Find(path) != nil {
		op = "replace"
	}
	patch, _ := json.Marshal([]any{map[string]any{"op": op, "path": path, "value": value}})
	if doc.Patch(patch) != nil {
		return errors.New("cannot merge agent settings")
	}
	return nil
}
