package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArtifactAddInline(t *testing.T) {
	taskID := "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/artifacts" {
			t.Fatalf("request = %s %s, want POST /api/v1/artifacts", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Idempotency-Key"); got == "" {
			t.Fatal("missing Idempotency-Key")
		}
		var body struct {
			Title     string `json:"title"`
			Kind      string `json:"kind"`
			MediaType string `json:"media_type"`
			Content   string `json:"content"`
			TaskID    string `json:"task_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.Title != "Patch" || body.Kind != "inline" || body.MediaType != "diff" || body.Content != "diff --git" || body.TaskID != taskID {
			t.Fatalf("body = %+v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f400-8e6f-7071-8283-4e5f60718293","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","title":"Patch","kind":"inline","media_type":"diff","content":"diff --git","content_omitted":false,"content_size_bytes":10,"ref":null,"content_sha256":"abc","task_id":"` + taskID + `","origin_post_id":null,"metadata":{},"created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"artifact", "add", "--title", "Patch", "--type", "diff", "--task", taskID, "--content", "diff --git"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"kind":"inline"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestArtifactAddURLUsesRef(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body["kind"] != "url" || body["ref"] != "https://example.test/report.md" {
			t.Fatalf("body = %v", body)
		}
		if _, ok := body["content"]; ok {
			t.Fatalf("content present for url artifact: %v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f400-8e6f-7071-8283-4e5f60718293","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","title":"Report","kind":"url","media_type":"markdown","content":null,"content_omitted":false,"content_size_bytes":null,"ref":"https://example.test/report.md","content_sha256":null,"task_id":null,"origin_post_id":null,"metadata":{},"created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"artifact", "add", "--title", "Report", "--type", "markdown", "--kind", "url", "--ref", "https://example.test/report.md"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
}

func TestArtifactGetContentWritesRawBody(t *testing.T) {
	artifactID := "0198f400-8e6f-7071-8283-4e5f60718293"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/artifacts/"+artifactID+"/content" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("raw\ncontent"))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"artifact", "get", artifactID, "--content"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if got := stdout.String(); got != "raw\ncontent" {
		t.Fatalf("stdout = %q", got)
	}
}

func TestArtifactListBuildsFilters(t *testing.T) {
	authorID := "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/artifacts" || query.Get("author") != authorID || query.Get("kind") != "git" || query.Get("limit") != "9" {
			t.Fatalf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-artifacts","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"artifact", "list", "--author", authorID, "--kind", "git", "--limit", "9"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"next_cursor":"next-artifacts"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}
