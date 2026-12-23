// Package auth handles client API keys, dashboard users and sessions.
package auth

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/dchya24/ai-gateway/internal/crypt"
)

const keyPrefix = "agw-"

// GenerateKey returns a new plaintext key and its display prefix.
func GenerateKey() (key, display string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	key = keyPrefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	return key, key[:10]
}

// HashKey is deterministic so keys can be looked up by index.
func HashKey(box *crypt.Box, key string) string {
	return hex.EncodeToString(box.HMAC(key))
}

// ExtractKey reads the key from headers only; query strings are never accepted.
func ExtractKey(r *http.Request) string {
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return r.Header.Get("x-api-key")
}
