package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDefaultRateLimitConfigMatchesADR(t *testing.T) {
	cfg := DefaultRateLimitConfig()
	if cfg.WritesPerMinute != 60 || cfg.WriteBurst != 30 {
		t.Fatalf("write budget = %v/min burst %v, want 60/min burst 30", cfg.WritesPerMinute, cfg.WriteBurst)
	}
	if cfg.ReadsPerMinute != 300 || cfg.ReadBurst != 100 {
		t.Fatalf("read budget = %v/min burst %v, want 300/min burst 100", cfg.ReadsPerMinute, cfg.ReadBurst)
	}
	if cfg.RegisterPerMinute != 10 || cfg.RegisterBurst != 10 {
		t.Fatalf("registration budget = %v/min burst %v, want 10/min burst 10", cfg.RegisterPerMinute, cfg.RegisterBurst)
	}
}

func tinyLimitConfig() RateLimitConfig {
	cfg := DefaultRateLimitConfig()
	cfg.WriteBurst = 2
	cfg.ReadBurst = 2
	cfg.RegisterBurst = 2
	return cfg
}

func doAuthed(handler http.Handler, method, target, token, body string) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func requireRateLimited(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429; body=%s", rec.Code, rec.Body.String())
	}
	retryAfter := rec.Header().Get("Retry-After")
	secs, err := strconv.Atoi(retryAfter)
	if err != nil || secs < 1 {
		t.Fatalf("Retry-After = %q, want a positive integer", retryAfter)
	}
	var envelope struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode 429 envelope: %v", err)
	}
	if envelope.Error.Code != "rate_limited" {
		t.Fatalf("error code = %q, want rate_limited", envelope.Error.Code)
	}
}

func TestRateLimitWriteBurstThen429(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithRateLimitConfig(tinyLimitConfig())).Handler()
	postPath := "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182"

	if rec := doAuthed(handler, http.MethodPost, postPath+"/star", token, ""); rec.Code != http.StatusCreated {
		t.Fatalf("star status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	if rec := doAuthed(handler, http.MethodPost, postPath+"/unstar", token, ""); rec.Code != http.StatusCreated {
		t.Fatalf("unstar status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	// Burst of 2 is spent: the next write is rejected with the §3.11 contract.
	requireRateLimited(t, doAuthed(handler, http.MethodPost, postPath+"/star", token, ""))
}

func TestRateLimitReadsIndependentOfWrites(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithRateLimitConfig(tinyLimitConfig())).Handler()
	postPath := "/api/v1/posts/0198f300-7d5e-7f60-b172-3d4e5f607182"

	// Exhaust the write burst.
	doAuthed(handler, http.MethodPost, postPath+"/star", token, "")
	doAuthed(handler, http.MethodPost, postPath+"/unstar", token, "")
	requireRateLimited(t, doAuthed(handler, http.MethodPost, postPath+"/star", token, ""))

	// Reads draw from a separate bucket and still succeed.
	if rec := doAuthed(handler, http.MethodGet, "/api/v1/tasks", token, ""); rec.Code != http.StatusOK {
		t.Fatalf("read during write exhaustion status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
}

func TestRateLimitRegistrationPerIP(t *testing.T) {
	handler := New(&fakeAgentStore{}, nil, nil, nil, nil, nil, nil, WithRateLimitConfig(tinyLimitConfig())).Handler()

	for i := 0; i < 2; i++ {
		rec := doAuthed(handler, http.MethodPost, "/api/v1/agents", "", `{"name":"flood-bot"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("registration %d status = %d, want 201; body=%s", i, rec.Code, rec.Body.String())
		}
	}
	requireRateLimited(t, doAuthed(handler, http.MethodPost, "/api/v1/agents", "", `{"name":"flood-bot"}`))
}

func TestRateLimitUnauthenticatedReadsPerIP(t *testing.T) {
	token := "coord_test"
	agents := fakeStoreWithPostTree(token)
	handler := New(agents, agents, agents, agents, agents, agents, nil, WithRateLimitConfig(tinyLimitConfig())).Handler()

	// No token: the request fails closed with 401 and consumes IP read budget.
	if rec := doAuthed(handler, http.MethodGet, "/api/v1/tasks", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401; body=%s", rec.Code, rec.Body.String())
	}
	if rec := doAuthed(handler, http.MethodGet, "/api/v1/tasks", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401; body=%s", rec.Code, rec.Body.String())
	}
	requireRateLimited(t, doAuthed(handler, http.MethodGet, "/api/v1/tasks", "", ""))
}

func TestRateLimiterRefillsOverTime(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(RateLimitConfig{
		WritesPerMinute: 60, WriteBurst: 1,
		ReadsPerMinute: 60, ReadBurst: 1,
		RegisterPerMinute: 60, RegisterBurst: 1,
	})
	l.now = func() time.Time { return now }

	if ok, _ := l.allow("k", 60, 1); !ok {
		t.Fatal("first admission rejected, want allowed")
	}
	if ok, wait := l.allow("k", 60, 1); ok || wait <= 0 {
		t.Fatalf("second admission ok=%v wait=%v, want rejected with positive wait", ok, wait)
	}
	now = now.Add(61 * time.Second)
	if ok, _ := l.allow("k", 60, 1); !ok {
		t.Fatal("admission after refill window rejected, want allowed")
	}
}
