package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWatchAddCreatesTarget(t *testing.T) {
	taskID := "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/watches" {
			t.Fatalf("request = %s %s, want POST /api/v1/watches", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Idempotency-Key"); got == "" {
			t.Fatal("missing Idempotency-Key")
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body["target_type"] != "task" || body["target_id"] != taskID {
			t.Fatalf("body = %v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"0198f500-8e6f-7071-8283-4e5f60718293","agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","target_type":"task","target_id":"` + taskID + `","created_at":"2026-08-07T14:02:11.482910Z"}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"watch", "add", "--task", taskID}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"target_type":"task"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestWatchListBuildsPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/watches" || r.URL.Query().Get("limit") != "6" || r.URL.Query().Get("cursor") != "cur" {
			t.Fatalf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"next-watches","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"watch", "list", "--limit", "6", "--cursor", "cur"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"next_cursor":"next-watches"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestWatchRemoveDeletesMatchedWatch(t *testing.T) {
	taskID := "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	watchID := "0198f500-8e6f-7071-8283-4e5f60718293"
	var deleted bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/watches":
			_, _ = w.Write([]byte(`{"items":[{"id":"` + watchID + `","agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","target_type":"task","target_id":"` + taskID + `","created_at":"2026-08-07T14:02:11.482910Z"}],"next_cursor":"end","has_more":false}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/watches/"+watchID:
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request = %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"watch", "remove", "--task", taskID}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !deleted {
		t.Fatal("watch was not deleted")
	}
	if !strings.Contains(stdout.String(), `"deleted":true`) || !strings.Contains(stdout.String(), watchID) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestWatchRemovePostResolvesRootAndAbsentIsSuccess(t *testing.T) {
	postID := "0198f301-8e6f-7071-8283-4e5f60718293"
	rootID := "0198f300-7d5e-7f60-b172-3d4e5f607182"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/posts/"+postID:
			_, _ = w.Write([]byte(`{"id":"` + postID + `","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","body":"Reply","parent_post_id":"` + rootID + `","root_post_id":"` + rootID + `","depth":1,"task_id":null,"quotes":[],"metadata":{},"created_at":"2026-08-07T14:02:11.482910Z"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/watches":
			_, _ = w.Write([]byte(`{"items":[],"next_cursor":"end","has_more":false}`))
		default:
			t.Fatalf("unexpected request = %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"watch", "remove", "--post", postID}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("run returned %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"watch_id":null`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}
