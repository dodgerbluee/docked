package secret

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func nothingSealed() (bool, error) { return false, nil }

func TestSealAndOpen(t *testing.T) {
	t.Cleanup(Reset)
	t.Setenv(KeyEnv, "")
	dir := t.TempDir()
	created, err := Load(dir, nothingSealed)
	if err != nil || !created {
		t.Fatalf("first load: created=%v err=%v", created, err)
	}
	if st, err := os.Stat(filepath.Join(dir, KeyFile)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", st, err)
	}
	a, err := Seal("token-one")
	if err != nil || !Sealed(a) || strings.Contains(a, "token-one") {
		t.Fatalf("sealed = %q, %v", a, err)
	}
	if created, err = Load(dir, nothingSealed); err != nil || created {
		t.Fatalf("second load must reuse the key: created=%v err=%v", created, err)
	}
	if got, err := Open(a); err != nil || got != "token-one" {
		t.Fatalf("open = %q, %v", got, err)
	}
	if got, err := Open("plain from an older release"); err != nil || got != "plain from an older release" {
		t.Fatalf("plain text = %q, %v", got, err)
	}
	if got, _ := Seal(""); got != "" {
		t.Fatalf("empty value sealed to %q", got)
	}
}

func TestOpenWithAnotherKey(t *testing.T) {
	t.Cleanup(Reset)
	t.Setenv(KeyEnv, "first key")
	if _, err := Load(t.TempDir(), nothingSealed); err != nil {
		t.Fatal(err)
	}
	sealed, _ := Seal("value")
	t.Setenv(KeyEnv, "second key")
	if _, err := Load(t.TempDir(), nothingSealed); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(sealed); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("err = %v, want ErrWrongKey", err)
	}
}

func TestAnEmptyKeyFileIsReplacedOnlyWhileNothingIsSealed(t *testing.T) {
	t.Cleanup(Reset)
	t.Setenv(KeyEnv, "")
	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, func() (bool, error) { return true, nil }); !errors.Is(err, ErrEmptyKeyFile) {
		t.Fatalf("err = %v, want ErrEmptyKeyFile", err)
	}
	if raw, _ := os.ReadFile(path); len(raw) != 0 {
		t.Fatal("the key file was changed although values need the old key")
	}
	created, err := Load(dir, nothingSealed)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if raw, _ := os.ReadFile(path); len(strings.TrimSpace(string(raw))) != 64 {
		t.Fatalf("key file = %q", raw)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 {
		t.Fatalf("left behind: %v", files)
	}
}

func TestProcessesThatStartTogetherShareOneKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	if err := writeKey(path, "first", false); err != nil {
		t.Fatal(err)
	}
	if err := writeKey(path, "second", false); err != nil {
		t.Fatal(err)
	}
	if key, err := readKey(path); err != nil || key != "first" {
		t.Fatalf("key = %q, %v", key, err)
	}
}
