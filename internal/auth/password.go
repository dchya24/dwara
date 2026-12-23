package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB (OWASP minimum profile, keeps RSS low)
	argonThreads = 1
	argonKeyLen  = 32
)

var b64 = base64.RawStdEncoding

// Only a few hashes run at once, so a login burst cannot exhaust memory.
var hashSlots = make(chan struct{}, 2)

func derive(pw string, salt []byte, t, m uint32, p uint8, n uint32) []byte {
	hashSlots <- struct{}{}
	// Hashing is rare and memory-hard: hand its buffer straight back to the OS.
	defer func() { debug.FreeOSMemory(); <-hashSlots }()
	return argon2.IDKey([]byte(pw), salt, t, m, p, n)
}

// HashPassword returns an encoded argon2id hash.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	h := derive(pw, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(h))
}

var dummy = sync.OnceValue(func() string { return HashPassword("dummy-password") })

// VerifyPassword compares in constant time. An unusable hash still costs a
// derivation so unknown users are not distinguishable by timing.
func VerifyPassword(encoded, pw string) bool {
	ok := true
	if !strings.HasPrefix(encoded, "$argon2id$") {
		encoded, ok = dummy(), false
	}
	p := strings.Split(encoded, "$")
	var m, t uint32
	var th uint8
	if len(p) != 6 {
		return false
	}
	if _, err := fmt.Sscanf(p[3], "m=%d,t=%d,p=%d", &m, &t, &th); err != nil {
		return false
	}
	salt, err1 := b64.DecodeString(p[4])
	want, err2 := b64.DecodeString(p[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := derive(pw, salt, t, m, th, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1 && ok
}

// RandomToken returns n random bytes, URL-safe encoded.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// TokenHash is what gets stored for a session token.
func TokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
