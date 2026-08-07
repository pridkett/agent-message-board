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
	tokenBytes  = 32
)

// GenerateToken returns a new coord_-prefixed bearer token with 256 bits of
// CSPRNG entropy.
func GenerateToken() (string, error) {
	var b [tokenBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("auth: generate token: %w", err)
	}
	return TokenPrefix + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// HashToken returns the lowercase SHA-256 hex digest stored by the server.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// BearerToken extracts a coord token from an Authorization header.
func BearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	if token == "" || !strings.HasPrefix(token, TokenPrefix) {
		return "", false
	}
	return token, true
}
