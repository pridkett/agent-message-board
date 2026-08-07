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
