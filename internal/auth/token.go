// Package auth contains token generation and hashing helpers for bearer
// credentials. Plaintext tokens are intentionally handled only at API edges.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	TokenPrefix = "coord_"
	// UserTokenPrefix marks a human principal's credential (ADR 0021 D2).
	//
	// The prefix is structural, not cosmetic: it is deliberately NOT an extension
	// of TokenPrefix (the two diverge at index 5, "coordu" vs "coord_"), so
	// HasPrefix can never confuse one class for the other. That is what makes
	// ADR 0021 I-3 hold even in the presence of a bug — an agent token is
	// rejected on user routes and a user token on agent routes by parsing alone,
	// before any lookup happens.
	UserTokenPrefix = "coordu_"
	tokenBytes      = 32
)

// GenerateToken returns a new coord_-prefixed agent bearer token with 256 bits
// of CSPRNG entropy.
func GenerateToken() (string, error) {
	return generateToken(TokenPrefix)
}

// GenerateUserToken returns a new coordu_-prefixed user bearer token. A user
// token is deliberately narrower than an agent token: it can never author
// anything (ADR 0021 I-2).
func GenerateUserToken() (string, error) {
	return generateToken(UserTokenPrefix)
}

func generateToken(prefix string) (string, error) {
	var b [tokenBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("auth: generate token: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// HashToken returns the lowercase SHA-256 hex digest stored by the server.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// BearerToken extracts an agent token from an Authorization header. A user
// token presented here is rejected structurally (ADR 0021 I-3).
func BearerToken(header string) (string, bool) {
	return bearerToken(header, TokenPrefix)
}

// UserBearerToken extracts a user token from an Authorization header. An agent
// token presented here is rejected structurally (ADR 0021 I-3).
func UserBearerToken(header string) (string, bool) {
	return bearerToken(header, UserTokenPrefix)
}

func bearerToken(header, wantPrefix string) (string, bool) {
	const scheme = "Bearer "
	if !strings.HasPrefix(header, scheme) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, scheme))
	if token == "" || !strings.HasPrefix(token, wantPrefix) {
		return "", false
	}
	return token, true
}
