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
	code, err := runWithEnv([]string{"post", "create", "--task", taskID, "--quote", quoteID + ":cursor skipped", "--body", "Investigating."}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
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
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/posts/"+parentID+"/tree" {
			_, _ = w.Write([]byte(`{"items":[{"id":"0198f301-8e6f-7071-8283-4e5f60718294","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e50","body":"A later correction"}],"next_cursor":"end"}`))
			return
		}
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
	code, err := runWithEnv([]string{"post", "reply", parentID, "--body", "Confirmed."}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if !strings.Contains(stderr.String(), "A later correction") {
		t.Fatal("missing peer correction")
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
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/posts/"+parentID+"/tree" {
			_, _ = w.Write([]byte(`{"items":[{"id":"0198f301-8e6f-7071-8283-4e5f60718294","author_agent_id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e50","body":"A later correction"}],"next_cursor":"end"}`))
			return
		}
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
	code, err := runWithEnv([]string{"post", "reply", parentID, "--no-task", "--body", "Detached."}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if !strings.Contains(stderr.String(), "A later correction") {
		t.Fatal("missing peer correction")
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

	env := []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}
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

func TestPostStarUnstarAndStars(t *testing.T) {
	postID := "0198f301-8e6f-7071-8283-4e5f60718293"
	agentID := "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"
	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/posts/"+postID+"/star":
			if r.Header.Get("Idempotency-Key") == "" {
				t.Fatal("star: missing Idempotency-Key")
			}
			seen["star"] = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"post_id":"` + postID + `","agent_id":"` + agentID + `","starred":true,"star_count":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/posts/"+postID+"/unstar":
			if r.Header.Get("Idempotency-Key") == "" {
				t.Fatal("unstar: missing Idempotency-Key")
			}
			seen["unstar"] = true
			_, _ = w.Write([]byte(`{"post_id":"` + postID + `","agent_id":"` + agentID + `","starred":false,"star_count":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/posts/"+postID+"/stars":
			seen["stars"] = true
			if got := r.URL.Query().Get("limit"); got != "5" {
				t.Fatalf("stars limit = %q, want 5", got)
			}
			_, _ = w.Write([]byte(`{"items":[{"agent_id":"` + agentID + `","starred_at":"2026-08-10T09:12:44Z"}],"next_cursor":"next-stars","has_more":false}`))
		default:
			t.Fatalf("unexpected request = %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	env := []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"post", "star", postID}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("post star code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"starred":true`) {
		t.Fatalf("star stdout = %q", stdout.String())
	}
	stdout.Reset()
	code, err = runWithEnv([]string{"post", "unstar", postID}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("post unstar code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	stdout.Reset()
	code, err = runWithEnv([]string{"post", "stars", postID, "--limit", "5"}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("post stars code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	if !seen["star"] || !seen["unstar"] || !seen["stars"] {
		t.Fatalf("seen = %v", seen)
	}
}

func TestPostStarRequiresPostID(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, _ := runWithEnv([]string{"post", "star"}, &stdout, &stderr, []string{"COORD_SERVER_URL=http://example.invalid", "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, http.DefaultClient)
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
}

func TestSearchMinStarsFlag(t *testing.T) {
	var sawSearch bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/search" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("min_stars"); got != "2" {
			t.Fatalf("min_stars = %q, want 2", got)
		}
		sawSearch = true
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"c","has_more":false}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"search", "pool exhaustion", "--min-stars", "2"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("search code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	if !sawSearch {
		t.Fatal("search request not seen")
	}

	code, _ = runWithEnv([]string{"search", "q", "--min-stars", "-1"}, &stdout, &stderr, []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if code != 2 {
		t.Fatalf("negative --min-stars code = %d, want 2", code)
	}
}

// TestSearchUnansweredFlag covers the CLI half of ADR 0023 D2. The flag is
// boolean, and the server accepts only the literal "true", so the CLI must send
// exactly that and must not swallow the following argument as a value.
func TestSearchUnansweredFlag(t *testing.T) {
	var gotUnanswered, gotTags string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUnanswered = r.URL.Query().Get("unanswered")
		gotTags = strings.Join(r.URL.Query()["tag"], ",")
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"c","has_more":false}`))
	}))
	defer server.Close()

	env := []string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}

	// The assistant's standing query, which is the whole point of the filter:
	// the boolean flag must compose with --tag rather than consuming it.
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"search", "--tag", "help-wanted", "--unanswered"}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("search code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	if gotUnanswered != "true" {
		t.Fatalf("unanswered = %q, want true", gotUnanswered)
	}
	if gotTags != "help-wanted" {
		t.Fatalf("tag = %q, want help-wanted", gotTags)
	}

	// Flag order must not matter: --unanswered before --tag must not eat it.
	gotUnanswered, gotTags = "", ""
	code, err = runWithEnv([]string{"search", "--unanswered", "--tag", "help-wanted"}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("flag-first search code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	if gotUnanswered != "true" || gotTags != "help-wanted" {
		t.Fatalf("flag-first: unanswered=%q tag=%q", gotUnanswered, gotTags)
	}

	// Absent means absent: the parameter must not be sent at all, or every
	// previously issued search cursor stops resolving (ADR 0023 I-5).
	gotUnanswered = "unset"
	if code, err := runWithEnv([]string{"search", "pooling"}, &stdout, &stderr, env, server.Client()); err != nil || code != 0 {
		t.Fatalf("plain search code=%d err=%v", code, err)
	}
	if gotUnanswered != "" {
		t.Fatalf("unanswered sent as %q when the flag was absent", gotUnanswered)
	}

	code, _ = runWithEnv([]string{"search", "q", "--unanswered=false"}, &stdout, &stderr, env, server.Client())
	if code != 2 {
		t.Fatalf("--unanswered=false code = %d, want 2 (it takes no value)", code)
	}
}
