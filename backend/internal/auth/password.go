package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// MinPasswordLength applies to new passwords. Shorter ones that already exist
// keep working.
const MinPasswordLength = 10

// PasswordTooShort is the message for a new password under the limit.
var PasswordTooShort = fmt.Sprintf("Password must be at least %d characters long", MinPasswordLength)

// argon2id settings (OWASP: 19 MiB, 2 passes, 1 lane).
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
	argonPrefix  = "$argon2id$"
)

// argonSlots bounds how many hashes run at once, so a burst of sign-ins cannot
// use up the memory of a small server.
var argonSlots = make(chan struct{}, 4)

func argonKey(password string, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte {
	argonSlots <- struct{}{}
	defer func() { <-argonSlots }()
	return argon2.IDKey([]byte(password), salt, time, memory, threads, keyLen)
}

// HashPassword hashes a password with argon2id.
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	key := argonKey(password, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("%sv=%d$m=%d,t=%d,p=%d$%s$%s", argonPrefix, argon2.Version,
		argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// CheckPassword compares a stored hash with a password. bcrypt hashes from
// earlier releases are still accepted; bcrypt reads the first 72 bytes only,
// which is how those hashes were made.
func CheckPassword(hash, password string) bool {
	if !strings.HasPrefix(hash, argonPrefix) {
		b := []byte(password)
		if len(b) > 72 {
			b = b[:72]
		}
		return bcrypt.CompareHashAndPassword([]byte(hash), b) == nil
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return false
	}
	var version int
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil || time < 1 || threads < 1 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	got := argonKey(password, salt, time, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// NeedsRehash reports whether a hash was made by an earlier release.
func NeedsRehash(hash string) bool { return !strings.HasPrefix(hash, argonPrefix) }

var dummyHash = sync.OnceValue(func() string {
	h, err := HashPassword("no account uses this password")
	if err != nil {
		panic(err)
	}
	return h
})

// spendPasswordCheck does the work of a password check without an account, so
// an unknown username takes as long to refuse as a wrong password.
func spendPasswordCheck(password string) { CheckPassword(dummyHash(), password) }
