package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Every read surface that ADR 0020 D6 says accepts `project` must actually
// accept it. The allow-lists are five separate structures in three different
// shapes, so adding a filter means editing all of them — and missing one is
// silent until a client tries it: `search` rejected `project` with
// "unknown query parameter" while feed and the list endpoints accepted it.
func TestProjectFilterAcceptedOnEveryReadSurface(t *testing.T) {
	const project = "019ff194-beb3-7d13-b867-75a8e15e378c"

	surfaces := []struct {
		name  string
		query string
		parse func(*http.Request) error
	}{
		{"feed", "?project=" + project, func(r *http.Request) error {
			_, err := parseFeedListOptions(r, time.Second)
			return err
		}},
		{"search", "?q=x&project=" + project, func(r *http.Request) error {
			_, err := parseSearchListOptions(r)
			return err
		}},
		{"tasks", "?project=" + project, func(r *http.Request) error {
			_, err := parseTaskListOptions(r, time.Second)
			return err
		}},
		{"posts", "?project=" + project, func(r *http.Request) error {
			_, err := parsePostListOptions(r, time.Second)
			return err
		}},
		{"artifacts", "?project=" + project, func(r *http.Request) error {
			_, err := parseArtifactListOptions(r, time.Second)
			return err
		}},
	}

	for _, surface := range surfaces {
		t.Run(surface.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/"+surface.name+surface.query, nil)
			if err := surface.parse(req); err != nil {
				t.Fatalf("%s rejected the project filter: %v", surface.name, err)
			}
		})
	}
}

// A malformed project is a client error, not a silently ignored parameter.
func TestProjectFilterRejectsMalformedUUID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed?project=not-a-uuid", nil)
	if _, err := parseFeedListOptions(req, time.Second); err == nil {
		t.Fatal("expected a malformed project filter to be rejected")
	}
}

// An absent filter means ALL projects, never "the current project" — the server
// has no ambient project (ADR 0020 I-7).
func TestAbsentProjectFilterMeansAllProjects(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed", nil)
	opts, err := parseFeedListOptions(req, time.Second)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.Project != nil {
		t.Fatalf("absent filter produced Project=%v, want nil", opts.Project)
	}
}
