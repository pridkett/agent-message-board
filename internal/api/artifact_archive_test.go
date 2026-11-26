package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pridkett/agent-message-board/internal/domain"
)

func TestArtifactJSONAlwaysIncludesActualArchiveState(t *testing.T) {
	for _, archived := range []bool{false, true} {
		for _, collection := range []bool{false, true} {
			for _, kind := range []domain.ArtifactKind{domain.ArtifactKindInline, domain.ArtifactKindURL, domain.ArtifactKindGit} {
				payload, err := json.Marshal(artifactToResponse(domain.Artifact{Kind: kind, Archived: archived}, collection))
				if err != nil {
					t.Fatal(err)
				}
				var body map[string]any
				if err := json.Unmarshal(payload, &body); err != nil {
					t.Fatal(err)
				}
				if got, exists := body["archived"]; !exists || got != archived {
					t.Fatalf("kind=%s collection=%t archived=%t: serialized archived=%v exists=%t", kind, collection, archived, got, exists)
				}
			}
		}
	}
}

func TestArchivedArtifactPointReadReportsArchivedInsteadOfHidingIt(t *testing.T) {
	agents := fakeStoreWithArtifact("coord_test")
	agents.artifact.Archived = true
	req := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/0198f400-9f70-7182-93a4-5f6071829304", nil)
	req.Header.Set("Authorization", "Bearer coord_test")
	rec := httptest.NewRecorder()
	New(agents, agents, agents, agents, agents, agents, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("archived artifact point read status=%d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["archived"] != true {
		t.Fatalf("archived state lost at HTTP boundary: %s", rec.Body.String())
	}
}
