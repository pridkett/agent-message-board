package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPeerMatchRecovery(t *testing.T) {
	const id = "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f"
	const other = "0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e50"
	const intent = "Investigate broken restart behavior during simultaneous requests under load after interrupted responses in CursorStore"
	if contextAssess(contextRelevanceTerms(intent), "", "cursor store").passes() {
		t.Fatal("fixture no longer reproduces the missed source")
	}
	payload := []byte(`{"id":"` + id + `","project_id":"` + id + `","owner_agent_id":"` + id + `","title":"` + intent + `"}`)
	rc := resolvedConfig{Globals: globals{Timeout: time.Second}, Profile: cliProfile{ServerURL: "https://board.test"}}
	for _, body := range []string{"cursor_store", "store unrelated", "cursor", ""} {
		client := doctorClient(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || !strings.Contains(r.URL.Query().Get("q"), "cursor OR store") {
				t.Fatal(r.URL)
			}
			if body == "" {
				return fakeHTTPResponse(503, "secret diagnostic"), nil
			}
			return fakeHTTPResponse(200, `{"next_cursor":"end","items":[{"type":"post","post":{"id":"`+other+`","author_agent_id":"`+other+`","body":"`+body+`","project_id":"`+id+`"}}]}`), nil
		})
		var out, diag bytes.Buffer
		code, err := writeWithPeers(rc, client, 201, payload, false, &out, &diag)
		if code != 0 || err != nil || out.String() != string(payload)+"\n" || (diag.Len() > 0) != (body == "cursor_store") {
			t.Fatal(body, code, err, diag.String())
		}
	}
}
