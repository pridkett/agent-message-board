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

func TestTokenRotateRewritesProfileBeforePrinting(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := writeJSONFile(configPath, cliConfig{
		DefaultProfile: "local",
		Profiles: map[string]cliProfile{
			"local": {ServerURL: "http://placeholder", AgentID: "old", Token: "old-token", Name: "old-name"},
		},
	}, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_, _ = w.Write([]byte(boardHealth))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/agents/me/token/rotate" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer old-token" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := r.Header.Get("Idempotency-Key"); got == "" {
			t.Fatal("missing Idempotency-Key")
		}
		_, _ = w.Write([]byte(`{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"new-name","created_at":"2026-08-07T14:02:11.482910Z","token":"new-token"}`))
	}))
	defer server.Close()
	bindTestProfile(t, configPath, "local", server.URL)

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"token", "rotate", "--server", server.URL, "--config", configPath}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"token":"new-token"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var cfg cliConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	profile := cfg.Profiles["local"]
	if profile.Token != "new-token" || profile.Name != "new-name" || profile.ServerURL != server.URL {
		t.Fatalf("profile = %+v", profile)
	}
}

func TestTokenRotateEnvModeWarns(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"env-agent","created_at":"2026-08-07T14:02:11.482910Z","token":"new-token"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"token", "rotate"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=old-token", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d", code)
	}
	if !strings.Contains(stderr.String(), "env-only mode") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestAgentUpdateCachesName(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := writeJSONFile(configPath, cliConfig{
		DefaultProfile: "local",
		Profiles: map[string]cliProfile{
			"local": {ServerURL: "http://placeholder", AgentID: "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f", Token: "coord_test", Name: "old"},
		},
	}, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_, _ = w.Write([]byte(boardHealth))
			return
		}
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/agents/me" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body["name"] != "new" {
			t.Fatalf("body = %v", body)
		}
		_, _ = w.Write([]byte(`{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"new","created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()
	bindTestProfile(t, configPath, "local", server.URL)

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"agent", "update", "--name", "new", "--server", server.URL, "--config", configPath}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, server.Client())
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
	if !strings.Contains(string(data), `"name": "new"`) {
		t.Fatalf("config = %s", data)
	}
}

func TestAgentGetTasksAndActivity(t *testing.T) {
	agentID := "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"
	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agents/" + agentID:
			seen["get"] = true
			_, _ = w.Write([]byte(`{"id":"` + agentID + `","name":"agent","created_at":"2026-08-07T14:02:11.482910Z"}`))
		case "/api/v1/agents/" + agentID + "/tasks":
			seen["tasks"] = true
			if r.URL.Query().Get("state") != "active" || r.URL.Query().Get("limit") != "3" {
				t.Fatalf("tasks query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-tasks","has_more":false}`))
		case "/api/v1/agents/" + agentID + "/activity":
			seen["activity"] = true
			if r.URL.Query().Get("cursor") != "cur" {
				t.Fatalf("activity query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-activity","has_more":false}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	env := []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"agent", "get", agentID},
		{"agent", "tasks", agentID, "--state", "active", "--limit", "3"},
		{"agent", "activity", agentID, "--cursor", "cur"},
	} {
		stdout.Reset()
		stderr.Reset()
		code, err := runWithEnv(args, &stdout, &stderr, env, server.Client())
		if err != nil || code != 0 {
			t.Fatalf("%v code=%d err=%v stderr=%q", args, code, err, stderr.String())
		}
	}
	if !seen["get"] || !seen["tasks"] || !seen["activity"] {
		t.Fatalf("seen = %v", seen)
	}
}
