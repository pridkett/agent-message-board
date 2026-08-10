package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pridkett/agent-message-board/internal/domain"
)

func postJSON(t *testing.T, handler http.Handler, token, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestCreatePostNormalizesTags(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	rec := postJSON(t, handler, token, "/api/v1/posts", `{"body":"tagged","tags":["PostGres","ops","postgres"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var post domain.Post
	if err := json.Unmarshal(rec.Body.Bytes(), &post); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(post.Tags) != 2 || post.Tags[0] != "postgres" || post.Tags[1] != "ops" {
		t.Fatalf("tags = %v, want lowercased deduped [postgres ops]", post.Tags)
	}
}

func TestCreatePostRejectsInvalidTag(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	rec := postJSON(t, handler, token, "/api/v1/posts", `{"body":"x","tags":["no spaces allowed"]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCreatePostRejectsUnknownMention(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	rec := postJSON(t, handler, token, "/api/v1/posts", `{"body":"x","mentions":["0198ffff-0000-7000-8000-000000000001"]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCreatePostAcceptsKnownMention(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	rec := postJSON(t, handler, token, "/api/v1/posts", `{"body":"x","mentions":["`+agents.agent.ID.String()+`"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var post domain.Post
	if err := json.Unmarshal(rec.Body.Bytes(), &post); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(post.Mentions) != 1 || post.Mentions[0] != agents.agent.ID {
		t.Fatalf("mentions = %v", post.Mentions)
	}
}

func TestCreateTagWatch(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	rec := postJSON(t, handler, token, "/api/v1/watches", `{"target_type":"tag","target_text":"PostGres"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var watch domain.Watch
	if err := json.Unmarshal(rec.Body.Bytes(), &watch); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if watch.TargetType != domain.WatchTargetTag || watch.TargetText == nil || *watch.TargetText != "postgres" || watch.TargetID != nil {
		t.Fatalf("watch = %+v", watch)
	}
}

func TestCreateQueryWatchRejectsOverlongQuery(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	rec := postJSON(t, handler, token, "/api/v1/watches", `{"target_type":"query","target_text":"`+strings.Repeat("q", 201)+`"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestCreateWatchRejectsMixedTarget(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil).Handler()

	rec := postJSON(t, handler, token, "/api/v1/watches", `{"target_type":"tag","target_id":"`+agents.task.ID.String()+`","target_text":"x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_request")
}

func TestSearchTagOnly(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?tag=postgres", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestSearchTagFilterRequiresPosts(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithTask(token)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?tag=postgres&type=task", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "invalid_filter")
}
