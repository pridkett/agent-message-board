package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedSettings(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func setupCLI(t *testing.T, home string, args ...string) []setupFile {
	t.Helper()
	var out bytes.Buffer
	code, err := runWithEnv(append([]string{"setup"}, args...), &out, io.Discard, []string{"HOME=" + home, "COORD_SERVER_URL=http://stale.invalid", "COORD_TOKEN=private-test-marker"}, nil)
	if err != nil || code != 0 {
		t.Fatal(code, err)
	}
	var reply struct {
		Files []setupFile `json:"files"`
	}
	if err = json.Unmarshal(out.Bytes(), &reply); err != nil || strings.Contains(out.String(), "private-test-marker") {
		t.Fatal("unsafe setup output", err)
	}
	return reply.Files
}

func TestSetupPreservesOtherAgentsAndReconfigures(t *testing.T) {
	home := t.TempDir()
	originals := map[string]string{
		".codex/config.toml":              "# keep\n[mcp_servers.other]\ncommand = 'untouched'\n",
		".claude.json":                    `{"version":987654321034567890,"mcpServers":{"another":{"command":"untouched"}}}`,
		".claude/settings.json":           `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"untouched"}]}]}}`,
		".config/opencode/opencode.jsonc": "{ // keep\n \"mcp\":{\"other\":{\"command\":[\"untouched\"]},},\n}",
	}
	for path, data := range originals {
		seedSettings(t, filepath.Join(home, path), data)
	}
	args := []string{"--agents", "codex,claude,opencode,jimbo", "--server", "https://example.org/"}
	plan := setupCLI(t, home, append(args, "--dry-run")...)
	if len(plan) != 12 {
		t.Fatal(plan)
	}
	if _, err := os.Stat(filepath.Join(home, ".config/coord")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote settings")
	}
	for _, f := range setupCLI(t, home, args...) {
		data, err := os.ReadFile(f.Path)
		if err != nil || bytes.Contains(data, []byte("private-test-marker")) || bytes.Contains(data, []byte("stale.invalid")) {
			t.Fatal(f.Path, err)
		}
		if f.Kind != "skill" && !bytes.Contains(data, []byte("https://example.org")) {
			t.Fatal(f.Path)
		}
		rel, _ := filepath.Rel(home, f.Path)
		if old, ok := originals[rel]; ok {
			backup, err := os.ReadFile(f.Backup)
			if err != nil || string(backup) != old || !bytes.Contains(data, []byte("untouched")) {
				t.Fatal("lost settings", rel, err)
			}
			st, err := os.Stat(f.Backup)
			if err != nil || st.Mode().Perm() != 0600 {
				t.Fatal("backup permissions", err)
			}
			for _, marker := range []string{"// keep", "# keep", "987654321034567890"} {
				if strings.Contains(old, marker) && !bytes.Contains(data, []byte(marker)) {
					t.Fatal("lost", marker)
				}
			}
		}
	}
	for _, f := range setupCLI(t, home) {
		if f.Status != "unchanged" || f.Backup != "" {
			t.Fatal(f.Path, f.Status)
		}
	}
	for _, f := range setupCLI(t, home, "--server", "https://new.example.org") {
		if f.Kind == "skill" {
			continue
		}
		b, err := os.ReadFile(f.Path)
		if err != nil || bytes.Contains(b, []byte("https://example.org")) || !bytes.Contains(b, []byte("https://new.example.org")) {
			t.Fatal(f.Path, err)
		}
		if f.Kind == "hooks" && f.Agent != "opencode" && bytes.Count(b, []byte("session notice")) != 4 {
			t.Fatal("duplicate hook")
		}
	}
}

func TestSetupRefusesConflictBeforeWriting(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{".claude.json", `{"mcpServers":{"coord":{"command":"other"}}}`},
		{".claude/settings.json", `{"hooks":{"SessionStart":false}}`},
		{".codex/config.toml", "[mcp_servers.coord]\ncommand='other'"},
		{".config/opencode/opencode.jsonc", `{ malformed`},
		{".config/opencode/plugins/coord.js", "custom plugin"},
		{".config/opencode/skills/coordination-board/SKILL.md", "custom skill"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			home := t.TempDir()
			p := filepath.Join(home, tc.path)
			seedSettings(t, p, tc.body)
			code, err := runWithEnv([]string{"setup", "--server", "https://example.org"}, io.Discard, io.Discard, []string{"HOME=" + home}, nil)
			if err == nil || code == 0 {
				t.Fatal("expected conflict")
			}
			b, err := os.ReadFile(p)
			if err != nil || string(b) != tc.body {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(home, ".codex/hooks.json")); !os.IsNotExist(err) {
				t.Fatal("partial install")
			}
		})
	}
}

func TestSetupRollbackConcurrentEdit(t *testing.T) {
	home := t.TempDir()
	files := []setupFile{{Agent: "one", Kind: "mcp", Path: filepath.Join(home, "one")}, {Agent: "two", Kind: "hooks", Path: filepath.Join(home, "two")}, {Agent: "three", Kind: "skill", Path: filepath.Join(home, "three")}}
	seedSettings(t, files[0].Path, "original")
	for i := range files {
		if err := files[i].prepare(func([]byte) ([]byte, error) { return []byte("write"), nil }); err != nil {
			t.Fatal(err)
		}
	}
	seedSettings(t, files[2].Path, "another process")
	if applySetup(files) == nil {
		t.Fatal("expected conflict")
	}
	b, _ := os.ReadFile(files[0].Path)
	c, _ := os.ReadFile(files[2].Path)
	if _, err := os.Stat(files[1].Path); !os.IsNotExist(err) || string(b) != "original" || string(c) != "another process" {
		t.Fatal("lost concurrent edit or failed rollback")
	}
}

func TestSetupInputBoundary(t *testing.T) {
	home := t.TempDir()
	for _, args := range [][]string{{}, {"--server", "https://user:secret@example.org"}, {"--server", "https://example.org?secret"}, {"--server", "https://example.org", "--agents", "unknown"}} {
		code, err := runWithEnv(append([]string{"setup"}, args...), io.Discard, io.Discard, []string{"HOME=" + home, "COORD_SERVER_URL=http://stale.invalid"}, nil)
		if code != 2 || err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(code, err)
		}
	}
	if _, err := mcpGenericArgs([]string{"--timeout", "5", "setup"}); err == nil {
		t.Fatal("MCP must not edit global settings")
	}
}

func TestAgentDoctorChecksInstalledFilesWithoutMinting(t *testing.T) {
	home := t.TempDir()
	setupCLI(t, home, "--server", "https://example.org", "--agents", "codex,jimbo")
	ready := 200
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Host != "example.org" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected request")
		}
		switch r.URL.Path {
		case "/healthz":
			return fakeHTTPResponse(200, `{"status":"ok","product":"agent-message-board","api_version":"v1"}`), nil
		case "/readyz":
			return fakeHTTPResponse(ready, ""), nil
		default:
			t.Fatal("unexpected path")
		}
		return nil, nil
	})
	check := func(want int, marker string) {
		t.Helper()
		var out bytes.Buffer
		code, err := runWithEnv([]string{"doctor", "--agents", "--json"}, &out, io.Discard, []string{"HOME=" + home, "COORD_SERVER_URL=http://stale.invalid"}, client)
		if err != nil || code != want || !strings.Contains(out.String(), marker) || !strings.Contains(out.String(), "hooks=unsupported") || !strings.Contains(out.String(), "COORD_SERVER_URL differs") {
			t.Fatal(code, err, out.String())
		}
	}
	check(0, "first_use")
	ready = 503
	check(1, "HTTP 503")
	ready = 200
	seedSettings(t, filepath.Join(home, ".codex/hooks.json"), "{}")
	check(1, "hooks=stale")
}

func TestFacilitatorOptIn(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "jimbo", "skills", "board-facilitator", "SKILL.md")
	setupCLI(t, home, "--server", "https://example.org", "--agents", "jimbo,codex")
	setupCLI(t, home, "--jimbo-facilitator", "--dry-run")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected facilitator")
	}
	setupCLI(t, home, "--jimbo-facilitator")
	files := setupCLI(t, home)
	count := 0
	for _, f := range files {
		if f.Kind == "facilitator" {
			count++
			if f.Path != path || f.Status != "unchanged" || f.Agent != "jimbo" {
				t.Fatal(f)
			}
		}
	}
	if count != 1 {
		t.Fatal(files)
	}
}
