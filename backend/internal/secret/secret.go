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

// ErrEmptyKeyFile means the key file has no key in it, while saved values need
// the key that was there.
var ErrEmptyKeyFile = errors.New("the encryption key file is empty, but saved credentials were encrypted with the key it held; put the old key back, or delete the file to enter them again")

// Load installs the key from the environment, or from the key file in dir,
// creating that file when it is missing. An empty file is replaced only when
// sealed reports that nothing was encrypted yet. created reports a new key.
func Load(dir string, sealed func() (bool, error)) (created bool, err error) {
	if v := os.Getenv(KeyEnv); v != "" {
		return false, set([]byte(v))
	}
	path := filepath.Join(dir, KeyFile)
	key, err := readKey(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if key != "" {
		return false, set([]byte(key))
	}
	empty := err == nil
	if empty {
		used, err := sealed()
		if err != nil {
			return false, err
		}
		if used {
			return false, fmt.Errorf("%s: %w", path, ErrEmptyKeyFile)
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return false, fmt.Errorf("create encryption key: %w", err)
	}
	key = hex.EncodeToString(buf)
	if err := writeKey(path, key, empty); err != nil {
		return false, fmt.Errorf("save encryption key: %w", err)
	}
	// What is in the file counts: another process may have been faster.
	saved, err := readKey(path)
	if err != nil {
		return false, err
	}
	return saved == key, set([]byte(saved))
}

func readKey(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read encryption key: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

// writeKey puts a complete file in place or none at all. Unless replace is set,
// a file that is already there stays.
func writeKey(path, key string, replace bool) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+KeyFile+"-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) //nolint:errcheck // gone after a rename
	_, err = f.WriteString(key + "\n")
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if !replace {
		if err := os.Link(f.Name(), path); err == nil || errors.Is(err, os.ErrExist) {
			return syncDir(dir)
		}
		// Not every mount has hard links.
		if _, err := os.Stat(path); err == nil {
			return nil
		}
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	_ = d.Sync() // some mounts refuse this; the file itself is saved
	return nil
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
