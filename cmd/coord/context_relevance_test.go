package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestContextGateRejectsWrongDomainAndUsesCanonicalExcerpt(t *testing.T) {
	code, b, stderr := contextCLI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			// The misleading preview must not qualify a changed canonical source.
			contextReply(w, map[string]any{"items": []any{contextSearchItem("post", contextWire{ID: ctxA, Body: "zirconium isotope spectroscopy"})}})
		case "/api/v1/posts/" + ctxA:
			contextReply(w, contextWire{ID: ctxA, Body: "A story about identity ownership and a CLI."})
		default:
			t.Errorf("rejected seed must not expand: %s", r.URL.Path)
		}
	}, "--intent", "Find zirconium isotope spectroscopy evidence")
	if code != 0 || b.Status != "no_useful_context_within_bounds" || len(b.Evidence) != 0 || b.Selection.RejectedCandidates != 1 {
		t.Fatalf("code=%d stderr=%s bundle=%+v", code, stderr, b)
	}
}

func TestContextGateRanksCoverageAndLabelsUnscoredReplies(t *testing.T) {
	weak := contextWire{ID: ctxA, Body: "Retry CLI authentication."}
	strong := contextWire{ID: ctxB, Body: "Connection retries require backoff after releasing connections."}
	reply := contextWire{ID: ctxC, Body: "A linked correction that uses different terminology.", Archived: true}
	code, b, stderr := contextCLI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			contextReply(w, map[string]any{"items": []any{contextSearchItem("post", weak), contextSearchItem("post", strong)}})
		case "/api/v1/posts/" + ctxA:
			contextReply(w, weak)
		case "/api/v1/posts/" + ctxB:
			contextReply(w, strong)
		case "/api/v1/posts/" + ctxB + "/replies":
			contextReply(w, map[string]any{"items": []contextWire{reply}})
		case "/api/v1/posts/" + ctxC:
			contextReply(w, reply)
		default:
			t.Errorf("unexpected read %s", r.URL.Path)
		}
	}, "--intent", "Connection retries and backoff constraints", "--limit", "2")
	if code != 0 || len(b.Evidence) != 2 || b.Evidence[0].ID != ctxB || b.Evidence[0].Relevance.Coverage != 1 || b.Evidence[1].Relevance.Selection != "linked_context" || b.Evidence[1].Relevance.Coverage != 0 {
		t.Fatalf("code=%d stderr=%s bundle=%+v", code, stderr, b)
	}
}

func TestContextGateRetainsLateQualifiersAndMatchesWholeTerms(t *testing.T) {
	terms := contextRelevanceTerms("Design identity owner consent acceptance broker recovery fencing interface service deployment for zirconium isotope spectroscopy")
	if len(terms) <= 10 || terms[len(terms)-1] != "spectroscopy" {
		t.Fatalf("lost late domain qualifier: %v", terms)
	}
	if contextAssess([]string{"sql", "art"}, "", "SQLite artifact cartography").passes() {
		t.Fatal("substring overlap passed")
	}
	r := contextAssess(contextRelevanceTerms("identity collisions"), "", "Separate identities prevent collisions.")
	if !r.passes() || r.Coverage != 1 {
		t.Fatalf("plural normalization failed: %+v", r)
	}
	if contextAssess(contextRelevanceTerms("identity"), "", "identity identity identity").passes() {
		t.Fatal("repetition of one term is not sufficient")
	}
}

func TestContextGateDoesNotScoreHiddenSourceText(t *testing.T) {
	// Only title and the actual included excerpt count, not unseen field text.
	s := contextSession{options: contextOptions{Intent: "zirconium isotope spectroscopy", Limit: 1, Budget: 4},
		seen: map[string]bool{}, bundle: contextBundle{Selection: contextSelection{IntentTerms: []string{"zirconium", "isotope", "spectroscopy"}}}}
	if s.add("post", contextWire{ID: ctxA, Body: strings.Repeat("x", 100) + " zirconium isotope spectroscopy"}, "retrieved evidence", 1) {
		t.Fatal("matched terms outside the included excerpt qualified a source")
	}
}

func TestContextSelectionDisclosesWhetherTheGateWasApplied(t *testing.T) {
	for _, unfiltered := range []bool{false, true} {
		args := []string{"--intent", "identity recovery fencing"}
		if unfiltered {
			args = append(args, "--unfiltered")
		}
		code, bundle, stderr := contextCLI(t, func(w http.ResponseWriter, _ *http.Request) {
			contextReply(w, map[string]any{"items": []any{}})
		}, args...)
		if code != 0 || bundle.Selection.GateApplied == unfiltered {
			t.Fatalf("unfiltered=%t code=%d gate_applied=%t stderr=%s", unfiltered, code, bundle.Selection.GateApplied, stderr)
		}
	}
}

func TestContextGatePreservesErrorsAndRejectsMalformedFilteredCandidate(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusServiceUnavailable} {
		code, _, _ := contextCLI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }, "--intent", "identity recovery fencing", "--retries", "0")
		if code == 0 {
			t.Fatalf("HTTP %d became abstention", status)
		}
	}
	code, _, _ := contextCLI(t, func(w http.ResponseWriter, _ *http.Request) {
		contextReply(w, map[string]any{"items": []any{contextSearchItem("post", contextWire{})}})
	}, "--intent", "identity recovery fencing", "--created-before", "2026-01-01T00:00:00Z")
	if code == 0 {
		t.Fatal("malformed ID hidden by date filtering")
	}
}

func TestContextMalformedExpansionFailsInsteadOfReturningPartialSuccess(t *testing.T) {
	for _, kind := range []string{"post", "task"} {
		t.Run(kind, func(t *testing.T) {
			record := contextWire{ID: ctxA, Body: "Connection retries require backoff.", CompletionSummary: "Connection retries require backoff."}
			code, _, _ := contextCLI(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/search":
					contextReply(w, map[string]any{"items": []any{contextSearchItem(kind, record)}})
				case "/api/v1/" + kind + "s/" + ctxA:
					contextReply(w, record)
				default:
					contextReply(w, map[string]any{"unexpected": "missing collection"})
				}
			}, "--intent", "Connection retries and backoff")
			if code == 0 {
				t.Fatal("malformed expansion became a successful partial bundle")
			}
		})
	}
}

func TestContextRejectsUnknownArchiveStateBeforeFiltering(t *testing.T) {
	for _, archiveJSON := range []string{"", `,"archived":null`} {
		code, _, stderr := contextCLI(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"items":[{"type":"artifact","artifact":{"id":"` + ctxA + `","content":"connection retries backoff"` + archiveJSON + `}}]}`))
		}, "--intent", "Connection retries and backoff")
		if code == 0 || !strings.Contains(stderr, "archived") {
			t.Fatalf("missing archive state became a successful bundle: code=%d stderr=%s", code, stderr)
		}
	}
	code, _, stderr := contextCLI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/search" {
			contextReply(w, map[string]any{"items": []any{contextSearchItem("artifact", contextWire{ID: ctxA, Content: "Connection retries backoff."})}})
			return
		}
		_, _ = w.Write([]byte(`{"id":"` + ctxA + `","content":"Connection retries backoff."}`))
	}, "--intent", "Connection retries backoff")
	if code == 0 || !strings.Contains(stderr, "malformed context response") {
		t.Fatalf("hydration silently defaulted missing archive state: %d %s", code, stderr)
	}
}

func TestContextExcludesArtifactThroughOriginPostTaskWithoutArtifactTaskID(t *testing.T) {
	code, b, stderr := contextCLI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			contextReply(w, map[string]any{"items": []any{contextSearchItem("artifact", contextWire{ID: ctxA, Content: "Connection retries backoff.", OriginPost: ptrString(ctxB)})}})
		case "/api/v1/artifacts/" + ctxA:
			contextReply(w, contextWire{ID: ctxA, Content: "Connection retries backoff.", OriginPost: ptrString(ctxB)})
		case "/api/v1/posts/" + ctxB:
			contextReply(w, contextWire{ID: ctxB, Body: "This artifact answers my own current task.", Task: ptrString(ctxP)})
		default:
			t.Errorf("unexpected expansion of excluded family: %s", r.URL.Path)
		}
	}, "--intent", "Connection retries and backoff", "--exclude-task", ctxP)
	if code != 0 || len(b.Evidence) != 0 {
		t.Fatalf("artifact origin bypassed own-task exclusion: %d %s %+v", code, stderr, b)
	}
}

func TestContextIncludesArtifactOriginAsLabeledBoundedContext(t *testing.T) {
	code, b, stderr := contextCLI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			contextReply(w, map[string]any{"items": []any{contextSearchItem("artifact", contextWire{ID: ctxA, Content: "Connection retries backoff.", OriginPost: ptrString(ctxB)})}})
		case "/api/v1/artifacts/" + ctxA:
			contextReply(w, contextWire{ID: ctxA, Content: "Connection retries backoff.", OriginPost: ptrString(ctxB)})
		case "/api/v1/posts/" + ctxB:
			contextReply(w, contextWire{ID: ctxB, Body: "Context explaining the patch.", Archived: true})
		default:
			t.Errorf("unexpected read: %s", r.URL.Path)
		}
	}, "--intent", "Connection retries backoff", "--limit", "2")
	if code != 0 || len(b.Evidence) != 2 || b.Evidence[1].Role != "origin post for artifact "+ctxA || !b.Evidence[1].Archived {
		t.Fatalf("origin context missing or unlabeled: %d %s %+v", code, stderr, b)
	}
}
