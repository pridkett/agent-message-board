package main

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestCheckpointKey(t *testing.T) {
	rc := resolvedConfig{Profile: cliProfile{ServerURL: "https://example.test/path", AgentID: "one"}, Env: map[string]string{}}
	first := streamScope(rc, "feed", url.Values{"type": {"artifact", "post", "post"}})
	key := func(rc resolvedConfig, types ...string) string {
		return streamScope(rc, "feed", url.Values{"type": types, "limit": {"1"}}).key
	}
	if key(rc, "post", "artifact") != first.key || key(rc, "post") == first.key {
		t.Fatal("filter normalization")
	}
	other := rc
	other.Profile.ServerURL = "https://example.test/path2"
	if key(other) == key(rc) {
		t.Fatal("board collision")
	}
	other = rc
	other.Profile.AgentID = "two"
	if key(other) == key(rc) {
		t.Fatal("agent collision")
	}
}

type partialOutput struct{}

func (partialOutput) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestCheckpointAfterCompleteOutput(t *testing.T) {
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=http://board.test", "COORD_PROFILE=test", "COORD_TOKEN=fixture"}
	var cursors []string
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		cursors = append(cursors, r.URL.Query().Get("cursor"))
		return fakeHTTPResponse(200, `{"items":[],"next_cursor":"after","has_more":false}`), nil
	})
	if code, _ := runWithEnv([]string{"inbox", "--since-last"}, partialOutput{}, io.Discard, env, client); code == 0 {
		t.Fatal("short CLI output accepted")
	}
	for i, w := range []io.Writer{partialOutput{}, io.Discard, io.Discard, io.Discard} {
		s := mcpServer{out: w, env: env, client: client}
		args := "{}"
		if i == 1 {
			args = `{"peek":true}`
		}
		code, err := s.serve(strings.NewReader(toolCall(1, "coord_inbox", args)))
		if (code != 0) != (i == 0) {
			t.Fatal(code, err)
		}
	}
	if strings.Join(cursors, ",") != ",,,,after" {
		t.Fatalf("cursors: %q", cursors)
	}
	var out bytes.Buffer
	for _, cmd := range []string{"show", "reset", "show"} {
		out.Reset()
		if code, err := runWithEnv([]string{"cursor", cmd, "inbox"}, &out, io.Discard, env, client); code != 0 {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "fixture") {
			t.Fatal("credential in output")
		}
	}
	if strings.Contains(out.String(), "after") {
		t.Fatal("reset failed")
	}
}

func TestMCPProjectScopeAndAllProjectsOverride(t *testing.T) {
	const project = "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"
	env := []string{"HOME=" + t.TempDir(), "COORD_SERVER_URL=http://board.test", "COORD_PROFILE=test", "COORD_TOKEN=fixture"}
	var reads []string
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		reads = append(reads, q.Get("project")+"/"+q.Get("cursor"))
		return fakeHTTPResponse(200, `{"items":[],"next_cursor":"after","has_more":false}`), nil
	})
	s := mcpServer{g: globals{Project: project}, out: io.Discard, env: env, client: client}
	for i, args := range []string{"{}", `{"all_projects":true}`, "{}", `{"all_projects":true}`} {
		if code, err := s.serve(strings.NewReader(toolCall(i+1, "coord_inbox", args))); code != 0 || err != nil {
			t.Fatal(code, err)
		}
	}
	if strings.Join(reads, ",") != project+"/,/,"+project+"/after,/after" {
		t.Fatalf("unexpected project/cursor pairs: %q", reads)
	}
}
