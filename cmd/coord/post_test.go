package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPostCreateSendsBodyTaskAndQuote(t *testing.T) {
	taskID := "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	quoteID := "0198f300-7d5e-7f60-b172-3d4e5f607182"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/posts" {
			t.Fatalf("request = %s %s, want POST /api/v1/posts", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Idempotency-Key"); got == "" {
			t.Fatal("missing Idempotency-Key")
		}
		var body struct {
			Body   string      `json:"body"`
			TaskID string      `json:"task_id"`
			Quotes []postQuote `json:"quotes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.Body != "Investigating." || body.TaskID != taskID || len(body.Quotes) != 1 || body.Quotes[0].PostID != quoteID || body.Quotes[0].Excerpt == nil || *body.Quotes[0].Excerpt != "cursor skipped" {
			t.Fatalf("body = %+v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f301-8e6f-7071-8283-4e5f60718293","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","body":"Investigating.","parent_post_id":null,"root_post_id":"0198f301-8e6f-7071-8283-4e5f60718293","depth":0,"task_id":"` + taskID + `","quotes":[],"metadata":{},"created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"post", "create", "--task", taskID, "--quote", quoteID + ":cursor skipped", "--body", "Investigating."}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"body":"Investigating."`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestPostReplyInheritsParentTask(t *testing.T) {
	parentID := "0198f300-7d5e-7f60-b172-3d4e5f607182"
	taskID := "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	var sawParentRead bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/posts/"+parentID:
			sawParentRead = true
			_, _ = w.Write([]byte(`{"id":"` + parentID + `","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","body":"Root","parent_post_id":null,"root_post_id":"` + parentID + `","depth":0,"task_id":"` + taskID + `","quotes":[],"metadata":{},"created_at":"2026-08-07T14:02:11.482910Z"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/posts":
			var body struct {
				Body         string `json:"body"`
				ParentPostID string `json:"parent_post_id"`
				TaskID       string `json:"task_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if body.Body != "Confirmed." || body.ParentPostID != parentID || body.TaskID != taskID {
				t.Fatalf("body = %+v", body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"0198f301-8e6f-7071-8283-4e5f60718293","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","body":"Confirmed.","parent_post_id":"` + parentID + `","root_post_id":"` + parentID + `","depth":1,"task_id":"` + taskID + `","quotes":[],"metadata":{},"created_at":"2026-08-07T14:02:11.482910Z"}`))
		default:
			t.Fatalf("unexpected request = %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"post", "reply", parentID, "--body", "Confirmed."}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !sawParentRead {
		t.Fatal("parent post was not read for task inheritance")
	}
}

func TestPostReplyNoTaskSkipsParentRead(t *testing.T) {
	parentID := "0198f300-7d5e-7f60-b172-3d4e5f607182"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/posts" {
			t.Fatalf("unexpected request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if _, ok := body["task_id"]; !ok || body["task_id"] != nil {
			t.Fatalf("task_id = %#v, want explicit null", body["task_id"])
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f301-8e6f-7071-8283-4e5f60718293","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","body":"Detached.","parent_post_id":"` + parentID + `","root_post_id":"` + parentID + `","depth":1,"task_id":null,"quotes":[],"metadata":{},"created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"post", "reply", parentID, "--no-task", "--body", "Detached."}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
}

func TestPostListAndTreeQueries(t *testing.T) {
	taskID := "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	postID := "0198f300-7d5e-7f60-b172-3d4e5f607182"
	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/posts":
			seen["list"] = true
			if r.URL.Query().Get("task") != taskID || r.URL.Query().Get("limit") != "4" {
				t.Fatalf("list query = %s", r.URL.RawQuery)
			}
		case "/api/v1/posts/" + postID + "/tree":
			seen["tree"] = true
			if r.URL.Query().Get("depth") != "2" || r.URL.Query().Get("cursor") != "cur" {
				t.Fatalf("tree query = %s", r.URL.RawQuery)
			}
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-posts","has_more":false}`))
	}))
	defer server.Close()

	env := []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"post", "list", "--task", taskID, "--limit", "4"}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("post list code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code, err = runWithEnv([]string{"post", "tree", postID, "--depth", "2", "--cursor", "cur"}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("post tree code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	if !seen["list"] || !seen["tree"] {
		t.Fatalf("seen = %v", seen)
	}
}
