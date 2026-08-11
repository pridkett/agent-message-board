package auth

import (
	"strings"
	"testing"
)

func TestGenerateTokenShape(t *testing.T) {
	token, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken() error = %v", err)
	}
	if !strings.HasPrefix(token, TokenPrefix) {
		t.Fatalf("token %q does not have prefix %q", token, TokenPrefix)
	}
	if got, want := len(strings.TrimPrefix(token, TokenPrefix)), 43; got != want {
		t.Fatalf("token body length = %d, want %d", got, want)
	}
}

func TestHashToken(t *testing.T) {
	got := HashToken("coord_test")
	if len(got) != 64 {
		t.Fatalf("hash length = %d, want 64", len(got))
	}
	for _, r := range got {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			t.Fatalf("hash contains non-lowercase-hex rune %q", r)
		}
	}
}

func TestBearerToken(t *testing.T) {
	token, ok := BearerToken("Bearer coord_abc")
	if !ok || token != "coord_abc" {
		t.Fatalf("BearerToken returned %q, %v", token, ok)
	}

	if _, ok := BearerToken("Bearer nope"); ok {
		t.Fatal("BearerToken accepted token without coord_ prefix")
	}
	if _, ok := BearerToken("Basic coord_abc"); ok {
		t.Fatal("BearerToken accepted non-bearer scheme")
	}
}

// ADR 0021 I-3 rests on the two prefixes being disjoint rather than nested: if
// UserTokenPrefix were an extension of TokenPrefix, every HasPrefix check in the
// codebase would accept a user token wherever an agent token is expected.
func TestTokenPrefixesAreDisjoint(t *testing.T) {
	if strings.HasPrefix(UserTokenPrefix, TokenPrefix) {
		t.Fatalf("user prefix %q extends agent prefix %q; the classes could be confused",
			UserTokenPrefix, TokenPrefix)
	}
	if strings.HasPrefix(TokenPrefix, UserTokenPrefix) {
		t.Fatalf("agent prefix %q extends user prefix %q", TokenPrefix, UserTokenPrefix)
	}
}

// A user token must be rejected on agent routes and an agent token on user
// routes, by parsing alone and before any database lookup.
func TestBearerTokenRejectsTheOtherCredentialClass(t *testing.T) {
	agentToken, err := GenerateToken()
	if err != nil {
		t.Fatalf("generate agent token: %v", err)
	}
	userToken, err := GenerateUserToken()
	if err != nil {
		t.Fatalf("generate user token: %v", err)
	}

	if _, ok := BearerToken("Bearer " + userToken); ok {
		t.Fatal("agent parser accepted a user token")
	}
	if _, ok := UserBearerToken("Bearer " + agentToken); ok {
		t.Fatal("user parser accepted an agent token")
	}
	if got, ok := BearerToken("Bearer " + agentToken); !ok || got != agentToken {
		t.Fatal("agent parser rejected its own token")
	}
	if got, ok := UserBearerToken("Bearer " + userToken); !ok || got != userToken {
		t.Fatal("user parser rejected its own token")
	}
}
