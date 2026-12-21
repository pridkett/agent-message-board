package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWatchRemoveRejectsIncompleteList(t *testing.T) {
	const taskID = "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	const watchID = "0198f500-8e6f-7071-8283-4e5f60718293"
	match := `{"id":"` + watchID + `","target_type":"task","target_id":"` + taskID + `"}`
	for name, payload := range map[string]string{
		"missing items":        `{"next_cursor":"end","has_more":false}`,
		"null items":           `{"items":null,"next_cursor":"end","has_more":false}`,
		"missing has_more":     `{"items":[],"next_cursor":"end"}`,
		"null has_more":        `{"items":[],"next_cursor":"end","has_more":null}`,
		"missing cursor":       `{"items":[],"has_more":false}`,
		"null cursor":          `{"items":[],"next_cursor":null,"has_more":false}`,
		"empty continuation":   `{"items":[],"next_cursor":"","has_more":true}`,
		"null item":            `{"items":[null],"next_cursor":"end","has_more":false}`,
		"missing target":       `{"items":[{"id":"` + watchID + `","target_type":"task"}],"next_cursor":"end","has_more":false}`,
		"invalid target ID":    `{"items":[{"id":"` + watchID + `","target_type":"task","target_id":"bad"}],"next_cursor":"end","has_more":false}`,
		"empty text target":    `{"items":[{"id":"` + watchID + `","target_type":"query","target_text":""}],"next_cursor":"end","has_more":false}`,
		"unknown target type":  `{"items":[{"id":"` + watchID + `","target_type":"other"}],"next_cursor":"end","has_more":false}`,
		"invalid matching ID":  `{"items":[{"id":"bad","target_type":"task","target_id":"` + taskID + `"}],"next_cursor":"end","has_more":false}`,
		"ambiguous target":     `{"items":[{"id":"` + watchID + `","target_type":"task","target_id":"` + taskID + `","target_text":"extra"}],"next_cursor":"end","has_more":false}`,
		"match before invalid": `{"items":[` + match + `,null],"next_cursor":"end","has_more":false}`,
		"match in bad page":    `{"items":[` + match + `],"next_cursor":"","has_more":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			deletes := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					deletes++
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = w.Write([]byte(payload))
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			code, err := runWithEnv([]string{"watch", "remove", "--task", taskID}, &stdout, &stderr,
				[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
			if code != 1 || err == nil || stdout.Len() != 0 || deletes != 0 {
				t.Fatalf("invalid list accepted: code=%d err=%v stdout=%q deletes=%d", code, err, stdout.String(), deletes)
			}
		})
	}
}

func TestWatchRemoveBoundsNonterminatingPagination(t *testing.T) {
	for _, repeated := range []bool{true, false} {
		t.Run(fmt.Sprintf("repeated_cursor_%t", repeated), func(t *testing.T) {
			reads, deletes := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					deletes++
					w.WriteHeader(http.StatusNoContent)
					return
				}
				reads++
				// A terminal safety page keeps this regression finite on the old implementation.
				cursor := "opaque+cursor/=="
				if !repeated {
					cursor = fmt.Sprintf("opaque-%d", reads)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "next_cursor": cursor, "has_more": reads <= 10})
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			code, err := runWithEnv([]string{"watch", "remove", "--tag", "postgres"}, &stdout, &stderr,
				[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
			if code != 1 || err == nil || stdout.Len() != 0 || deletes != 0 || reads != 10 {
				t.Fatalf("unbounded scan: code=%d err=%v stdout=%q reads=%d deletes=%d", code, err, stdout.String(), reads, deletes)
			}
		})
	}
}

func TestWatchRemoveValidPaginationTargets(t *testing.T) {
	const targetID = "0198f200-6c4d-7e5f-a061-2c3d4e5f6071"
	const rootID = "0198f300-7d5e-7f60-b172-3d4e5f607182"
	const watchID = "0198f500-8e6f-7071-8283-4e5f60718293"
	for _, targetType := range []string{"task", "agent", "post", "tag", "query"} {
		for _, absent := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_absent_%t", targetType, absent), func(t *testing.T) {
				reads, deletes, postReads := 0, 0, 0
				value, storedTarget := targetID, targetID
				if targetType == "post" {
					storedTarget = rootID
				}
				if targetType == "tag" || targetType == "query" {
					value = "postgres"
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch {
					case r.Method == http.MethodGet && r.URL.Path == "/api/v1/posts/"+targetID:
						postReads++
						_, _ = fmt.Fprintf(w, `{"root_post_id":%q}`, rootID)
					case r.Method == http.MethodGet && r.URL.Path == "/api/v1/watches":
						reads++
						if reads == 1 {
							_, _ = w.Write([]byte(`{"items":[],"next_cursor":"opaque+cursor/==","has_more":true}`))
							return
						}
						if reads != 2 || r.URL.Query().Get("cursor") != "opaque+cursor/==" {
							t.Errorf("cursor not echoed verbatim: %s", r.URL.RawQuery)
						}
						items := []any{}
						if !absent {
							item := map[string]any{"id": watchID, "target_type": targetType, "target_id": storedTarget, "target_text": nil}
							if targetType == "tag" || targetType == "query" {
								item["target_id"], item["target_text"] = nil, value
							}
							items = append(items, item)
						}
						_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "next_cursor": "", "has_more": false})
					case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/watches/"+watchID:
						deletes++
						w.WriteHeader(http.StatusNotFound) // concurrent removal remains success
					default:
						t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
						w.WriteHeader(http.StatusInternalServerError)
					}
				}))
				defer server.Close()
				var stdout, stderr bytes.Buffer
				code, err := runWithEnv([]string{"watch", "remove", "--" + targetType, value}, &stdout, &stderr,
					[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "HOME=" + t.TempDir()}, server.Client())
				wantDeletes := 1
				if absent {
					wantDeletes = 0
				}
				wantPostReads := 0
				if targetType == "post" {
					wantPostReads = 1
				}
				if code != 0 || err != nil || !strings.Contains(stdout.String(), `"deleted":true`) || reads != 2 || deletes != wantDeletes || postReads != wantPostReads {
					t.Fatalf("valid removal changed: code=%d err=%v stdout=%q reads=%d deletes=%d postReads=%d", code, err, stdout.String(), reads, deletes, postReads)
				}
			})
		}
	}
}
