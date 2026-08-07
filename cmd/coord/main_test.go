package main

import (
	"bytes"
	"encoding/json"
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
	if got := stdout.String(); got != "coord dev\n" {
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
	code, err := runWithEnv([]string{"whoami"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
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
	code, err := runWithEnv([]string{"feed", "--since-last", "--limit", "2", "--type", "post,artifact"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + home}, server.Client())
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
	code, err := runWithEnv([]string{"search", "cursor skip", "--type", "post,task", "--state", "active", "--limit", "5"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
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
