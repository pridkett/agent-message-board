package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWatchTextTargetRoundtrip(t *testing.T) {
	for _, tc := range []struct {
		name, kind, input string
	}{
		{"mixed-case tag", "tag", "PoStGrEs"},
		{"verbatim query", "query", "  Postgres OR \"Cursor Migration\"  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const watchID = "0198f500-8e6f-7071-8283-4e5f60718293"
			stored := ""
			deletes := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/api/v1/watches":
					var body struct {
						TargetType string `json:"target_type"`
						TargetText string `json:"target_text"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode create: %v", err)
					}
					if body.TargetType != tc.kind {
						t.Errorf("created type = %q, want %q", body.TargetType, tc.kind)
					}
					stored = body.TargetText
					if tc.kind == "tag" {
						stored = strings.ToLower(stored) // API's canonical tag identity
					} else if stored != tc.input {
						t.Errorf("query changed during create: %q, want %q", stored, tc.input)
					}
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{"id": watchID, "target_type": tc.kind, "target_id": nil, "target_text": stored})
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/watches":
					_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]any{"id": watchID, "target_type": tc.kind, "target_id": nil, "target_text": stored}}, "next_cursor": "", "has_more": false})
				case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/watches/"+watchID:
					deletes++
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusInternalServerError)
				}
			}))
			defer server.Close()
			for _, verb := range []string{"add", "remove"} {
				var stdout, stderr bytes.Buffer
				code, err := runWithEnv([]string{"watch", verb, "--" + tc.kind, tc.input}, &stdout, &stderr,
					[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
				if code != 0 || err != nil {
					t.Fatalf("%s code=%d err=%v stderr=%q", verb, code, err, stderr.String())
				}
				if verb == "remove" && (deletes != 1 || !strings.Contains(stdout.String(), watchID)) {
					t.Fatalf("same target did not remove created watch: deletes=%d stdout=%q", deletes, stdout.String())
				}
			}
		})
	}
}

func TestWatchQueryRemovalDoesNotNormalizeIdentity(t *testing.T) {
	for _, input := range []string{"postgres", "Postgres", "  postgres  "} {
		t.Run(input, func(t *testing.T) {
			deletes := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					deletes++
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = w.Write([]byte(`{"items":[{"id":"0198f500-8e6f-7071-8283-4e5f60718293","target_type":"query","target_id":null,"target_text":"  Postgres  "}],"next_cursor":"","has_more":false}`))
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			code, err := runWithEnv([]string{"watch", "remove", "--query", input}, &stdout, &stderr,
				[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
			if code != 0 || err != nil || deletes != 0 || !strings.Contains(stdout.String(), `"watch_id":null`) {
				t.Fatalf("different query removed watch: code=%d err=%v deletes=%d stdout=%q", code, err, deletes, stdout.String())
			}
		})
	}
}
