package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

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

// ErrBusy refuses a password that would have to wait too long for its turn.
var ErrBusy = errors.New("The server is busy. Try again in a moment.")

// One hash uses 19 MiB and a full core, so only a few run at once and a few
// more wait. Beyond that a burst of sign-ins is refused instead of using up the
// memory of a small server.
const maxHashesWaiting = 20

var (
	hashSlots     = make(chan struct{}, 3)
	hashesWaiting atomic.Int32
)

// inHashSlot runs fn when it is its turn.
func inHashSlot(fn func()) error {
	select {
	case hashSlots <- struct{}{}:
	default:
		if hashesWaiting.Add(1) > maxHashesWaiting {
			hashesWaiting.Add(-1)
			return ErrBusy
		}
		hashSlots <- struct{}{}
		hashesWaiting.Add(-1)
	}
	defer func() { <-hashSlots }()
	fn()
	return nil
}

// HashPassword hashes a password with argon2id.
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	var key []byte
	if err := inHashSlot(func() {
		key = argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	}); err != nil {
		return "", err
	}
	return encodeHash(salt, key), nil
}

func encodeHash(salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("%sv=%d$m=%d,t=%d,p=%d$%s$%s", argonPrefix, argon2.Version,
		argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// CheckPassword compares a stored hash with a password. bcrypt hashes from
// earlier releases are still accepted; bcrypt reads the first 72 bytes only,
// which is how those hashes were made. The error is ErrBusy.
func CheckPassword(hash, password string) (matches bool, err error) {
	if !strings.HasPrefix(hash, argonPrefix) {
		b := []byte(password)
		if len(b) > 72 {
			b = b[:72]
		}
		err = inHashSlot(func() { matches = bcrypt.CompareHashAndPassword([]byte(hash), b) == nil })
		return matches, err
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return false, nil
	}
	var version int
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, nil
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil || time < 1 || threads < 1 {
		return false, nil
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, nil
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, nil
	}
	err = inHashSlot(func() {
		got := argon2.IDKey([]byte(password), salt, time, memory, threads, uint32(len(want)))
		matches = subtle.ConstantTimeCompare(got, want) == 1
	})
	return matches, err
}

// NeedsRehash reports whether a hash was made by an earlier release.
func NeedsRehash(hash string) bool { return !strings.HasPrefix(hash, argonPrefix) }

// dummyHash is checked when there is no account or no password, so an unknown
// username takes as long to refuse as a wrong password. No password matches it.
var dummyHash = sync.OnceValue(func() string {
	return encodeHash(make([]byte, 16), make([]byte, argonKeyLen))
})
