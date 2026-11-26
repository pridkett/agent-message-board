package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

const ctxA = "00000000-0000-4000-8000-000000000001"
const ctxB = "00000000-0000-4000-8000-000000000002"
const ctxC = "00000000-0000-4000-8000-000000000003"
const ctxP = "00000000-0000-4000-8000-000000000004"

func contextCLI(t *testing.T, handler http.HandlerFunc, args ...string) (int, contextBundle, string) {
	t.Helper()
	server := httptest.NewServer(handler)
	defer server.Close()
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv(append([]string{"context"}, args...), &stdout, &stderr,
		[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
	if err != nil {
		stderr.WriteString(err.Error())
	}
	var b contextBundle
	if code == 0 {
		if e := json.Unmarshal(stdout.Bytes(), &b); e != nil {
			t.Fatalf("invalid bundle: %v %s", e, stdout.String())
		}
	}
	return code, b, stderr.String()
}

// Assembly regression scenarios explicitly retain the original selection policy.
func contextUnfilteredCLI(t *testing.T, handler http.HandlerFunc, args ...string) (int, contextBundle, string) {
	return contextCLI(t, handler, append(args, "--unfiltered")...)
}

func contextReply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func contextSearchItem(kind string, r contextWire) map[string]any {
	return map[string]any{"type": kind, kind: r}
}

func TestContextHydratesSourcesExpandsRepliesAndNeverWrites(t *testing.T) {
	root := contextWire{ID: ctxA, Body: "Original pool size hypothesis.", Author: ctxC}
	reply := contextWire{ID: ctxB, Body: "Correction: release connection before retry backoff.", Author: ctxP, Archived: true}
	code, b, stderr := contextUnfilteredCLI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected mutation %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer coord_test" {
			t.Error("missing credential")
		}
		switch r.URL.Path {
		case "/api/v1/search":
			if r.URL.Query().Has("project") {
				t.Error("default discovery must remain global")
			}
			stale := root
			stale.Body = "STALE SEARCH BODY"
			contextReply(w, map[string]any{"items": []any{contextSearchItem("post", stale)}})
		case "/api/v1/posts/" + ctxA:
			contextReply(w, root)
		case "/api/v1/posts/" + ctxA + "/replies":
			contextReply(w, map[string]any{"items": []contextWire{reply}, "has_more": true})
		case "/api/v1/posts/" + ctxB:
			contextReply(w, reply)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}, "--intent", "Fix pool retry delays", "--limit", "2")
	if code != 0 {
		t.Fatalf("code=%d %s", code, stderr)
	}
	if len(b.Evidence) != 2 || b.Evidence[0].Excerpt.Text != root.Body || !b.Evidence[1].Archived {
		t.Fatalf("unexpected evidence %+v", b.Evidence)
	}
	if b.Evidence[1].Rank != 0 || b.Evidence[1].Author != ctxP {
		t.Fatal("reply lost provenance")
	}
	if len(b.Warnings) == 0 {
		t.Fatal("missing truncation warning")
	}
}

func TestContextExcludesOwnTaskAndFutureTaskVersions(t *testing.T) {
	own := ctxA
	items := []any{
		contextSearchItem("task", contextWire{ID: ctxA, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}),
		contextSearchItem("post", contextWire{ID: ctxB, Task: &own, CreatedAt: "2026-01-01T00:00:00Z"}),
		contextSearchItem("task", contextWire{ID: ctxC, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-10-01T00:00:00Z"}),
		contextSearchItem("post", contextWire{ID: ctxP, CreatedAt: "2026-02-01T00:00:00Z"}),
	}
	code, b, stderr := contextUnfilteredCLI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			if r.URL.Query().Get("created_before") != "2026-06-01T00:00:00Z" {
				t.Error("missing cutoff")
			}
			contextReply(w, map[string]any{"items": items})
		case "/api/v1/posts/" + ctxP:
			contextReply(w, contextWire{ID: ctxP, Body: "Prior evidence.", CreatedAt: "2026-02-01T00:00:00Z"})
		default:
			t.Errorf("should not hydrate excluded/future source %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}, "--intent", "Find prior task work", "--exclude-task", ctxA, "--created-before", "2026-06-01T00:00:00Z", "--limit", "1")
	if code != 0 || len(b.Evidence) != 1 || b.Evidence[0].ID != ctxP {
		t.Fatalf("%d %s %+v", code, stderr, b)
	}
}

func TestContextProjectScopeRechecksHydratedRecord(t *testing.T) {
	code, b, stderr := contextUnfilteredCLI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			if r.URL.Query().Get("project") != ctxP {
				t.Error("missing explicit scope")
			}
			contextReply(w, map[string]any{"items": []any{contextSearchItem("post", contextWire{ID: ctxA, Project: ptrString(ctxP)})}})
		case "/api/v1/posts/" + ctxA:
			contextReply(w, contextWire{ID: ctxA, Body: "Moved to a different scope.", Project: ptrString(ctxB)})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}, "--intent", "Find a connection fix", "--project", ctxP)
	if code != 0 || len(b.Evidence) != 0 {
		t.Fatalf("%d %s %+v", code, stderr, b)
	}
}

func ptrString(s string) *string { return &s }

func TestContextEmptyIsDistinctFromUnavailable(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			code, _, _ := contextUnfilteredCLI(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				contextReply(w, map[string]any{"error": map[string]string{"code": "unavailable", "message": "test"}})
			}, "--intent", "Find prior work", "--retries", "0")
			if code == 0 {
				t.Fatal("HTTP failure became successful empty bundle")
			}
		})
	}
	code, b, stderr := contextUnfilteredCLI(t, func(w http.ResponseWriter, _ *http.Request) { contextReply(w, map[string]any{"items": []any{}}) }, "--intent", "Find nonexistent evidence")
	if code != 0 || b.Status != "no_evidence_within_bounds" || len(b.Evidence) != 0 {
		t.Fatalf("%d %s %+v", code, stderr, b)
	}
}

func TestContextMalformedOrTruncatedSearchFailsExplicitly(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		code, _, _ := contextUnfilteredCLI(t, func(w http.ResponseWriter, _ *http.Request) {
			if truncated {
				w.Header().Set("Content-Length", "10000")
				_, _ = w.Write([]byte(`{"items":[`))
				return
			}
			contextReply(w, map[string]any{"unexpected": "missing items"})
		}, "--intent", "Find prior work", "--retries", "0")
		if code == 0 {
			t.Fatalf("malformed/truncated response became success; truncated=%t", truncated)
		}
	}
}

func TestContextRejectsMismatchedSourceIdentity(t *testing.T) {
	code, _, _ := contextUnfilteredCLI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/search" {
			contextReply(w, map[string]any{"items": []any{contextSearchItem("post", contextWire{ID: ctxA})}})
			return
		}
		contextReply(w, contextWire{ID: ctxB, Body: "Wrong source."})
	}, "--intent", "Find prior work")
	if code != 1 {
		t.Fatalf("code=%d", code)
	}
}

func TestContextLiteralUsesUnmodifiedIntent(t *testing.T) {
	intent := "Avoid repeated writes when an HTTP response is lost"
	calls := 0
	code, b, _ := contextUnfilteredCLI(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("q") != intent {
			t.Error("literal intent rewritten")
		}
		contextReply(w, map[string]any{"items": []any{}})
	}, "--intent", intent, "--literal")
	if code != 0 || calls != 1 || b.QueryStrategy != "literal_fts_v1" {
		t.Fatalf("%d %d %+v", code, calls, b)
	}
}

func TestContextUnicodeExcerptIntegrityAndBudget(t *testing.T) {
	text := strings.Repeat("海の世界。", 50) + " Release connections before retry backoff. " + strings.Repeat("é", 100)
	e := contextWindow("body", text, []string{"retry"}, 75)
	if utf8.RuneCountInString(e.Text) > 75 || string([]rune(text)[e.Start:e.End]) != e.Text || !strings.Contains(e.Text, "retry") {
		t.Fatalf("bad excerpt %+v", e)
	}
	if e.FieldSHA256 != contextWindow("body", text, nil, 1).FieldSHA256 {
		t.Fatal("hash changed with excerpt")
	}
	if !e.Partial || e.FieldChars != utf8.RuneCountInString(text) {
		t.Fatal("clipped Unicode excerpt lost full-field size/partial disclosure")
	}
	full := contextWindow("body", "海é", nil, 10)
	if full.Partial || full.FieldChars != 2 {
		t.Fatal("complete field incorrectly labeled partial")
	}
}

func TestContextRequestBudgetAndUsageErrors(t *testing.T) {
	s := contextSession{bundle: contextBundle{HTTPRequests: contextRequestLimit, Warnings: []string{}}}
	ok, err := s.get("/must-not-call", url.Values{}, new(any))
	if ok || err != nil || s.bundle.HTTPRequests != contextRequestLimit || len(s.bundle.Warnings) != 1 {
		t.Fatal("request budget not enforced")
	}
	for _, args := range [][]string{{"--intent", "x", "--project", "a-name"}, {"--intent", "x", "--budget", "24001"}, {"--intent", "x", "--intent", "y"}, {"--intent", "x", "--include-archived"}} {
		code, _, _ := contextUnfilteredCLI(t, func(_ http.ResponseWriter, _ *http.Request) { t.Error("invalid input made a request") }, args...)
		if code != 2 {
			t.Errorf("%v code=%d", args, code)
		}
	}
}
