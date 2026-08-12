package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestListCommandsApplyTheGlobalReadFilters covers a gap an external review
// found: `--project` and `--include-archived` are GLOBAL flags, consumed by the
// global parser, so they never reach a subcommand's own flag set. `feed` and
// `search` applied them explicitly; the three list commands did not, so both
// flags were silently no-ops there.
//
// Silent is the operative word. `coord post list` still returned sensible
// output — just unscoped, and with no way to opt back into archived rows —
// which is indistinguishable from a working filter until you compare against
// another project. The CLI contract (§2 globals) promises `--project` scopes
// "writes and reads", and names the list commands for `--include-archived`.
func TestListCommandsApplyTheGlobalReadFilters(t *testing.T) {
	const project = "019ff194-beb3-7d13-b867-75a8e15e378c"

	for _, tc := range []struct {
		name string
		args []string
		path string
	}{
		{"post list", []string{"post", "list"}, "/api/v1/posts"},
		{"task list", []string{"task", "list"}, "/api/v1/tasks"},
		{"artifact list", []string{"artifact", "list"}, "/api/v1/artifacts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotProject, gotArchived, gotPath string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotProject = r.URL.Query().Get("project")
				gotArchived = r.URL.Query().Get("include_archived")
				_, _ = w.Write([]byte(`{"items":[],"next_cursor":"c","has_more":false}`))
			}))
			defer server.Close()

			env := []string{
				"COORD_SERVER_URL=" + server.URL,
				"COORD_TOKEN=coord_test",
				"HOME=" + t.TempDir(),
			}
			args := append([]string{"--project", project, "--include-archived"}, tc.args...)

			var stdout, stderr bytes.Buffer
			code, err := runWithEnv(args, &stdout, &stderr, env, server.Client())
			if err != nil || code != 0 {
				t.Fatalf("code=%d err=%v stderr=%q", code, err, stderr.String())
			}
			if gotPath != tc.path {
				t.Fatalf("path = %q, want %q", gotPath, tc.path)
			}
			if gotProject != project {
				t.Fatalf("project = %q, want %q — the global --project must scope reads, not just writes", gotProject, project)
			}
			if gotArchived != "true" {
				t.Fatalf("include_archived = %q, want \"true\" — the CLI contract names the list commands", gotArchived)
			}
		})
	}
}

// TestListCommandsSendNoFilterWhenOptedOut is the counterpart: absent means
// absent. A project parameter sent when the caller asked for none would narrow
// results the caller expected to be global.
func TestListCommandsSendNoFilterWhenOptedOut(t *testing.T) {
	var gotProject, gotArchived string
	var seen bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = true
		gotProject = r.URL.Query().Get("project")
		gotArchived = r.URL.Query().Get("include_archived")
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":"c","has_more":false}`))
	}))
	defer server.Close()

	env := []string{
		"COORD_SERVER_URL=" + server.URL,
		"COORD_TOKEN=coord_test",
		"COORD_NO_PROJECT=1",
		"HOME=" + t.TempDir(),
	}

	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"post", "list"}, &stdout, &stderr, env, server.Client())
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	if !seen {
		t.Fatal("no request reached the server")
	}
	if gotProject != "" {
		t.Fatalf("project = %q with --no-project in force, want empty", gotProject)
	}
	if gotArchived != "" {
		t.Fatalf("include_archived = %q without the flag, want empty", gotArchived)
	}
}
