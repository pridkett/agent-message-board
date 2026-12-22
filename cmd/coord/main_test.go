package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run returned %d, want 0; stderr=%q", code, stderr.String())
	}
	if got := stdout.String(); got != "coord "+buildVersion()+"\n" {
		t.Fatalf("stdout = %q, want version line", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestMissingCommandIsUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("run returned %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "usage: coord") {
		t.Fatalf("stderr = %q, want usage", stderr.String())
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"frobnicate"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("run returned %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), `unknown command "frobnicate"`) {
		t.Fatalf("stderr = %q, want unknown command message", stderr.String())
	}
}

func TestRegisterPostsAndSavesProfile(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_, _ = w.Write([]byte(boardHealth))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/agents" {
			t.Fatalf("request = %s %s, want POST /api/v1/agents", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Fatalf("Authorization = %q, want empty", got)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body["name"] != "refactor-lead" {
			t.Fatalf("name = %q", body["name"])
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"refactor-lead","created_at":"2026-08-07T14:02:11.482910Z","token":"coord_test"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"register", "--name", "refactor-lead", "--server", server.URL, "--config", configPath}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"token":"coord_test"`) {
		t.Fatalf("stdout = %q, want registration body", stdout.String())
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var cfg cliConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	profile := cfg.Profiles["default"]
	if cfg.DefaultProfile != "default" || profile.ServerURL != server.URL || profile.AgentID == "" || profile.Token != "coord_test" || profile.Name != "refactor-lead" {
		t.Fatalf("saved config = %+v", cfg)
	}
}

func TestRegisterUsesAutomaticHarnessProfile(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	workspace := filepath.Join(t.TempDir(), "same-repo")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_, _ = w.Write([]byte(boardHealth))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"codex-worker","created_at":"2026-08-07T14:02:11.482910Z","token":"coord_auto"}`))
	}))
	defer server.Close()

	env := []string{
		"HOME=" + t.TempDir(),
		"PWD=" + workspace,
		"CODEX_THREAD_ID=019fe648-4558-7603-b165-9229b0cde055",
	}
	wantProfile := activeProfileName(globals{}, cliConfig{}, envMap(env))
	if !strings.HasPrefix(wantProfile, "auto-codex-same-repo-") {
		t.Fatalf("automatic profile = %q, want codex workspace profile", wantProfile)
	}

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"register", "--name", "codex-worker", "--server", server.URL, "--config", configPath}, &stdout, &stderr, env, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var cfg cliConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if cfg.DefaultProfile != wantProfile {
		t.Fatalf("default profile = %q, want %q", cfg.DefaultProfile, wantProfile)
	}
	if cfg.Profiles[wantProfile].Token != "coord_auto" {
		t.Fatalf("auto profile = %+v", cfg.Profiles[wantProfile])
	}
	if _, ok := cfg.Profiles["default"]; ok {
		t.Fatalf("unexpected shared default profile in config: %+v", cfg.Profiles)
	}
}

func TestAutomaticHarnessProfilesDifferBySession(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "same-repo")
	base := []string{"HOME=" + t.TempDir(), "PWD=" + workspace}
	first := append(base, "CODEX_THREAD_ID=session-a")
	second := append(base, "CODEX_THREAD_ID=session-b")

	firstProfile := activeProfileName(globals{}, cliConfig{}, envMap(first))
	secondProfile := activeProfileName(globals{}, cliConfig{}, envMap(second))
	if firstProfile == secondProfile {
		t.Fatalf("automatic profiles matched: %q", firstProfile)
	}
}

func TestExplicitProfileOverridesAutomaticHarnessProfile(t *testing.T) {
	env := []string{
		"HOME=" + t.TempDir(),
		"PWD=" + t.TempDir(),
		"CODEX_THREAD_ID=session-a",
	}
	got := activeProfileName(globals{Profile: "shared-reviewer"}, cliConfig{DefaultProfile: "local"}, envMap(env))
	if got != "shared-reviewer" {
		t.Fatalf("profile = %q, want explicit profile", got)
	}
}

func TestWhoamiUsesAutomaticHarnessProfileBeforeConfigDefault(t *testing.T) {
	autoEnv := []string{
		"HOME=" + t.TempDir(),
		"PWD=" + filepath.Join(t.TempDir(), "same-repo"),
		"CODEX_THREAD_ID=session-a",
	}
	autoProfile := activeProfileName(globals{}, cliConfig{}, envMap(autoEnv))
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := writeJSONFile(configPath, cliConfig{
		DefaultProfile: "default",
		Profiles: map[string]cliProfile{
			"default": {
				ServerURL: "http://default.invalid",
				Token:     "default-token",
			},
			autoProfile: {
				ServerURL: "http://auto.invalid",
				Token:     "auto-token",
			},
		},
	}, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_, _ = w.Write([]byte(boardHealth))
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer auto-token" {
			t.Fatalf("Authorization = %q, want auto token", got)
		}
		_, _ = w.Write([]byte(`{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"codex-worker","created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()
	bindTestProfile(t, configPath, autoProfile, server.URL)

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"whoami", "--server", server.URL, "--config", configPath}, &stdout, &stderr, autoEnv, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"name":"codex-worker"`) {
		t.Fatalf("stdout = %q, want whoami body", stdout.String())
	}
}

func TestWhoamiUsesEnvCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/agents/me" {
			t.Fatalf("request = %s %s, want GET /api/v1/agents/me", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer coord_test" {
			t.Fatalf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"refactor-lead","created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"whoami"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"name":"refactor-lead"`) {
		t.Fatalf("stdout = %q, want whoami body", stdout.String())
	}
}

func TestFeedBuildsQueryAndSavesCursor(t *testing.T) {
	home := t.TempDir()
	var sawCursor string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/feed" {
			t.Fatalf("request = %s %s, want GET /api/v1/feed", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query["type"][0] != "post" || query["type"][1] != "artifact" || query.Get("limit") != "2" {
			t.Fatalf("query = %v", query)
		}
		sawCursor = query.Get("cursor")
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-feed","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"feed", "--since-last", "--limit", "2", "--type", "post,artifact"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + home}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if sawCursor != "" {
		t.Fatalf("cursor = %q, want empty on first --since-last", sawCursor)
	}

	statePath := filepath.Join(home, ".local", "state", "coord", "cursors.json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read cursor state: %v", err)
	}
	if !strings.Contains(string(data), `"cursor": "next-feed"`) {
		t.Fatalf("state = %s", data)
	}
}

func TestSearchBuildsQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/search" || query.Get("q") != "cursor skip" || query.Get("state") != "active" || query.Get("limit") != "5" {
			t.Fatalf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		if query["type"][0] != "post" || query["type"][1] != "task" {
			t.Fatalf("type query = %v", query["type"])
		}
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-search","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"search", "cursor skip", "--type", "post,task", "--state", "active", "--limit", "5"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"next_cursor":"next-search"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestTaskCreateSendsIdempotentWrite(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/tasks" {
			t.Fatalf("request = %s %s, want POST /api/v1/tasks", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer coord_test" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := r.Header.Get("Idempotency-Key"); got == "" {
			t.Fatal("missing Idempotency-Key")
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body["title"] != "Patch cursor bug" || body["description"] != "Use seq cursor." {
			t.Fatalf("body = %v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f200-6c4d-7e5f-a061-2c3d4e5f6071","owner_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","title":"Patch cursor bug","description":"Use seq cursor.","state":"active","completion_summary":null,"created_at":"2026-08-07T14:02:11.482910Z","updated_at":"2026-08-07T14:02:11.482910Z","closed_at":null}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"task", "create", "--title", "Patch cursor bug", "--description", "Use seq cursor."}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"state":"active"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestTaskListBuildsFilters(t *testing.T) {
	ownerID := "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/tasks" || query.Get("owner") != ownerID || query.Get("limit") != "7" || query.Get("cursor") != "cur" {
			t.Fatalf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		if query["state"][0] != "active" || query["state"][1] != "completed" {
			t.Fatalf("state query = %v", query["state"])
		}
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-tasks","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"task", "list", "--owner", ownerID, "--state", "active", "--state", "completed", "--limit", "7", "--cursor", "cur"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"next_cursor":"next-tasks"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestTaskCompleteRequiresSummary(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"task", "complete", "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"}, &stdout, &stderr, []string{"COORD_SERVER_URL=http://example.test", "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, http.DefaultClient)
	if err == nil {
		t.Fatal("runWithEnv error = nil, want usage error")
	}
	if code != 2 {
		t.Fatalf("run returned %d, want 2", code)
	}
	if !strings.Contains(err.Error(), "requires a summary") {
		t.Fatalf("error = %q", err.Error())
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("stdout=%q stderr=%q, want no output before top-level error handling", stdout.String(), stderr.String())
	}
}

func TestTaskHistoryUsesEventsEndpoint(t *testing.T) {
	taskID := "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/tasks/"+taskID+"/events" || r.URL.Query().Get("limit") != "3" {
			t.Fatalf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-events","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"task", "history", taskID, "--limit", "3"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"next_cursor":"next-events"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestCursorShowAndReset(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(home, ".local", "state", "coord", "cursors.json")
	if err := writeJSONFile(statePath, cursorState{
		Version: 1,
		Cursors: map[string]map[string]*cursorSlot{
			"env": {
				"feed": {Cursor: "feed-cur", SavedAt: "2026-08-07T14:31:07Z"},
			},
		},
	}, 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}

	var stdout, stderr bytes.Buffer
	env := []string{"COORD_SERVER_URL=http://example.test", "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + home}
	code, err := runWithEnv([]string{"cursor", "show"}, &stdout, &stderr, env, http.DefaultClient)
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"profile":"env"`) || !strings.Contains(stdout.String(), `"cursor":"feed-cur"`) || !strings.Contains(stdout.String(), `"inbox":null`) {
		t.Fatalf("stdout = %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code, err = runWithEnv([]string{"cursor", "reset", "feed"}, &stdout, &stderr, env, http.DefaultClient)
	if err != nil {
		t.Fatalf("runWithEnv reset error: %v", err)
	}
	if code != 0 {
		t.Fatalf("reset returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"removed":true`) {
		t.Fatalf("stdout = %q", stdout.String())
	}

	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	if strings.Contains(string(data), "feed-cur") {
		t.Fatalf("state still contains removed cursor: %s", data)
	}
}

func TestSkillInstallDryRunDefaultsToAllGlobalTargets(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"skill", "install", "--dry-run"}, &stdout, &stderr, []string{"HOME=" + home}, http.DefaultClient)
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}

	var result struct {
		Skill   string               `json:"skill"`
		Targets []skillInstallTarget `json:"targets"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("decode stdout: %v; stdout=%q", err, stdout.String())
	}
	if result.Skill != coordinationSkillName {
		t.Fatalf("skill = %q", result.Skill)
	}
	want := map[string]string{
		"antigravity": filepath.Join(home, ".gemini", "config", "skills", coordinationSkillName, "SKILL.md"),
		"claude":      filepath.Join(home, ".claude", "skills", coordinationSkillName, "SKILL.md"),
		"codex":       filepath.Join(home, ".codex", "skills", coordinationSkillName, "SKILL.md"),
		"gemini-cli":  filepath.Join(home, ".gemini", "skills", coordinationSkillName, "SKILL.md"),
		"jimbo":       filepath.Join(home, ".config", "jimbo", "skills", coordinationSkillName, "SKILL.md"),
		"muse":        filepath.Join(home, ".muse", "skills", coordinationSkillName, "SKILL.md"),
		"opencode":    filepath.Join(home, ".config", "opencode", "skills", coordinationSkillName, "SKILL.md"),
	}
	if len(result.Targets) != len(want) {
		t.Fatalf("targets = %d, want %d: %+v", len(result.Targets), len(want), result.Targets)
	}
	for _, target := range result.Targets {
		if target.Status != "would-install" || target.Scope != "global" {
			t.Fatalf("target = %+v, want global would-install", target)
		}
		if want[target.Agent] != target.Path {
			t.Fatalf("%s path = %q, want %q", target.Agent, target.Path, want[target.Agent])
		}
		if _, err := os.Stat(target.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry run touched %s: %v", target.Path, err)
		}
	}
}

func TestSkillInstallProjectScopeWritesSelectedAgents(t *testing.T) {
	workdir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(workdir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	})

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"skill", "install", "--agent", "codex,gemini-cli", "--scope", "project"}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, http.DefaultClient)
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}

	for _, path := range []string{
		filepath.Join(workdir, ".codex", "skills", coordinationSkillName, "SKILL.md"),
		filepath.Join(workdir, ".gemini", "skills", coordinationSkillName, "SKILL.md"),
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read installed skill %s: %v", path, err)
		}
		if !strings.Contains(string(data), "name: coordination-board") {
			t.Fatalf("installed skill = %q, want coordination skill", string(data[:min(len(data), 80)]))
		}
	}
}

func TestSkillInstallDoesNotOverwriteDifferentContentWithoutForce(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, ".codex", "skills", coordinationSkillName, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	if err := os.WriteFile(target, []byte("custom skill\n"), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"skill", "install", "--agent", "codex"}, &stdout, &stderr, []string{"HOME=" + home}, http.DefaultClient)
	if err == nil {
		t.Fatal("runWithEnv error = nil, want overwrite error")
	}
	if code != 1 {
		t.Fatalf("run returned %d, want 1", code)
	}
	if !strings.Contains(err.Error(), "pass --force to overwrite") {
		t.Fatalf("error = %q", err.Error())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if string(data) != "custom skill\n" {
		t.Fatalf("target was overwritten: %q", data)
	}

	stdout.Reset()
	stderr.Reset()
	code, err = runWithEnv([]string{"skill", "install", "--agent", "codex", "--dry-run"}, &stdout, &stderr, []string{"HOME=" + home}, http.DefaultClient)
	if err != nil {
		t.Fatalf("dry-run runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("dry-run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"status":"would-conflict"`) || !strings.Contains(stdout.String(), `"overwrites":true`) {
		t.Fatalf("dry-run stdout = %q, want conflict status", stdout.String())
	}
}

func TestFeedSinceLastReplaysUnscopedLegacyCursor(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(home, ".local", "state", "coord", "cursors.json")
	if err := writeJSONFile(statePath, cursorState{
		Version: 1,
		Cursors: map[string]map[string]*cursorSlot{
			"env": {
				"feed": {Cursor: "stored-env-cursor", SavedAt: "2026-08-07T14:31:07Z"},
			},
		},
	}, 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("cursor"); got != "" {
			t.Fatalf("cursor = %q, want replay from start", got)
		}
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-env-cursor","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"feed", "--since-last"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + home}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
}
