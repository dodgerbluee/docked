// Package secret encrypts the credentials Docked keeps for other services
// (registry tokens, runner keys, webhook addresses, SSO client secrets) before
// they are written to the database.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// KeyEnv overrides the key file. Any text works; it is hashed to a key.
const KeyEnv = "DOCKED_ENCRYPTION_KEY"

// KeyFile is the name of the generated key file, kept beside the database.
const KeyFile = "encryption_key"

// prefix marks a sealed value. Values without it were written by a release
// that stored them as plain text and are still readable.
const prefix = "enc:v1:"

// ErrWrongKey means a value was sealed with a different key.
var ErrWrongKey = errors.New("the saved value cannot be decrypted with the current encryption key")

var current atomic.Pointer[cipher.AEAD]

// Load installs the key from the environment, or from the key file in dir,
// creating that file when it is missing. created reports a new key.
func Load(dir string) (created bool, err error) {
	if v := os.Getenv(KeyEnv); v != "" {
		return false, set([]byte(v))
	}
	path := filepath.Join(dir, KeyFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		key := strings.TrimSpace(string(raw))
		if key == "" {
			return false, fmt.Errorf("the encryption key file %s is empty", path)
		}
		return false, set([]byte(key))
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read encryption key: %w", err)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return false, fmt.Errorf("create encryption key: %w", err)
	}
	key := hex.EncodeToString(buf)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, fmt.Errorf("save encryption key: %w", err)
	}
	if _, err := f.WriteString(key + "\n"); err != nil {
		f.Close()
		return false, fmt.Errorf("save encryption key: %w", err)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return false, fmt.Errorf("save encryption key: %w", err)
	}
	return true, set([]byte(key))
}

func set(material []byte) error {
	sum := sha256.Sum256(material)
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	current.Store(&aead)
	return nil
}

// Enabled reports whether a key is installed.
func Enabled() bool { return current.Load() != nil }

// Sealed reports whether v is an encrypted value.
func Sealed(v string) bool { return strings.HasPrefix(v, prefix) }

// Seal encrypts v. An empty value stays empty, and a process without a key
// (a unit test) stores the value as it is.
func Seal(v string) (string, error) {
	aead := current.Load()
	if v == "" || aead == nil {
		return v, nil
	}
	nonce := make([]byte, (*aead).NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("seal secret: %w", err)
	}
	return prefix + base64.RawStdEncoding.EncodeToString((*aead).Seal(nonce, nonce, []byte(v), nil)), nil
}

// Open returns the original value. Plain text from an earlier release is
// returned unchanged.
func Open(v string) (string, error) {
	if !Sealed(v) {
		return v, nil
	}
	aead := current.Load()
	if aead == nil {
		return "", ErrWrongKey
	}
	raw, err := base64.RawStdEncoding.DecodeString(v[len(prefix):])
	if err != nil || len(raw) < (*aead).NonceSize() {
		return "", ErrWrongKey
	}
	n := (*aead).NonceSize()
	plain, err := (*aead).Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", ErrWrongKey
	}
	return string(plain), nil
}

// Reset removes the installed key. For tests.
func Reset() { current.Store(nil) }
