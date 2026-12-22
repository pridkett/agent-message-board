package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRootRedirect(t *testing.T) {
	// None of these requests should reach the database.
	handler := routes(nil)
	for _, tc := range []struct {
		method, path string
		status       int
		location     string
	}{
		{"GET", "/", http.StatusFound, "/ui/feed"},
		{"HEAD", "/", http.StatusFound, "/ui/feed"},
		{"GET", "/?next=elsewhere", http.StatusFound, "/ui/feed"},
		{"POST", "/", http.StatusNotFound, ""},
		{"GET", "/missing", http.StatusNotFound, ""},
		{"GET", "/healthz", http.StatusOK, ""},
		{"GET", "/api/v1/agents/me", http.StatusUnauthorized, ""},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if got := rec.Header().Get("Location"); rec.Code != tc.status || got != tc.location {
				t.Fatalf("got %d %q, want %d %q", rec.Code, got, tc.status, tc.location)
			}
		})
	}
}
