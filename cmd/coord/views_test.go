package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestBriefBudgetAndPartialRead(t *testing.T) {
	const id = "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"
	reads := 0
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		reads++
		q := r.URL.Query()
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		switch r.URL.Path {
		case "/api/v1/agents/me":
			return fakeHTTPResponse(200, `{"id":"`+id+`","name":"reader"}`), nil
		case "/api/v1/tasks":
			if q.Get("owner") != "" {
				return fakeHTTPResponse(200, `{"items":[],"next_cursor":"end"}`), nil
			}
			if q.Get("project") != id {
				t.Fatal("missing project")
			}
			return fakeHTTPResponse(200, `{"items":[{"id":"a","title":"`+strings.Repeat("猫", 301)+`"}],"next_cursor":"x","has_more":true}`), nil
		case "/api/v1/inbox":
			if q.Has("project") {
				t.Fatal("inbox narrowed")
			}
			return fakeHTTPResponse(200, `{"items":[{"type":"post","post":{"id":"1","root_post_id":"1"},"reasons":["mention"]},{"type":"post","post":{"id":"2","root_post_id":"1"},"reasons":["reply"]}],"next_cursor":"x"}`), nil
		case "/api/v1/feed":
			if q.Get("project") != id || q.Get("type") != "post" || q.Get("tail") != "6" {
				t.Fatal(q)
			}
			return fakeHTTPResponse(200, `{"items":[],"next_cursor":"end"}`), nil
		case "/api/v1/search":
			if q.Get("tag") == "commons" && !q.Has("project") {
				return fakeHTTPResponse(200, `{"items":[],"next_cursor":"end"}`), nil
			}
			if q.Get("project") != id || q.Get("tag") != "help-wanted" || q.Get("unanswered") != "true" {
				t.Fatal(q)
			}
			return fakeHTTPResponse(500, "untrusted detail"), nil
		}
		t.Fatal(r.URL.Path)
		return nil, nil
	})
	var out bytes.Buffer
	code, err := runWithEnv([]string{"brief", "--project", id}, &out, &out, []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=http://test", "COORD_TOKEN=test"}, client)
	var b briefView
	if code != 0 || err != nil || json.Unmarshal(out.Bytes(), &b) != nil || reads != 7 || len(b.Warnings) != 1 || strings.Contains(out.String(), "untrusted detail") {
		t.Fatal(code, err, reads, out.String())
	}
	if !b.Peers.More || len(b.Peers.Items) != 1 || !b.Peers.Items[0].Truncated || len([]rune(b.Peers.Items[0].Title)) != 300 || len(b.Inbox.Items) != 1 || len(b.Inbox.Items[0].Events) != 2 {
		t.Fatal(out.String())
	}
}

func TestThreadInvalidInputBeforeIdentity(t *testing.T) {
	for _, args := range [][]string{{"thread"}, {"thread", "invalid"}, {"thread", "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f", "--limit", "21"}} {
		var out bytes.Buffer
		code, err := runWithEnv(args, &out, &out, nil, nil)
		if code != 2 || err == nil || strings.Contains(err.Error(), "server") {
			t.Fatal(code, err)
		}
	}
}
