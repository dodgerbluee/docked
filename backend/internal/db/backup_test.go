package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func backupFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "users.db")
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := Migrate(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	return database, path
}

func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func setVersion(t *testing.T, database *sql.DB, v int) {
	t.Helper()
	if _, err := database.Exec("DELETE FROM schema_migrations WHERE version > ?", v); err != nil {
		t.Fatal(err)
	}
}

func TestRepeatedFailedUpgradesKeepTheFirstCopy(t *testing.T) {
	database, path := backupFixture(t)
	setVersion(t, database, 19)
	first, err := Backup(t.Context(), database, path)
	if err != nil {
		t.Fatal(err)
	}
	// Every restart tries again with the same database.
	for range 5 {
		again, err := Backup(t.Context(), database, path)
		if err != nil || again != first {
			t.Fatalf("same database again: %s, %v; want %s", again, err, first)
		}
	}
	// And with one that a half-done upgrade keeps changing.
	for i := range 5 {
		time.Sleep(2 * time.Millisecond)
		if err := SetSystemSetting(t.Context(), database, "attempt", string(rune('0'+i))); err != nil {
			t.Fatal(err)
		}
		if _, err := Backup(t.Context(), database, path); err != nil {
			t.Fatal(err)
		}
	}
	dir := backupDir(path)
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("the first copy is gone: %v", err)
	}
	if got := namesIn(t, dir); len(got) != 2 {
		t.Fatalf("copies = %v, want the first and the last", got)
	}

	// A start that worked leaves the newest copy of each version.
	setVersion(t, database, 18)
	if _, err := Backup(t.Context(), database, path); err != nil {
		t.Fatal(err)
	}
	PruneBackups(path)
	got := backupsOf(dir)
	if len(got[19]) != 1 || len(got[18]) != 1 || len(namesIn(t, dir)) != 2 {
		t.Fatalf("copies after a good start = %v", got)
	}
	var attempt string
	copied, _ := sql.Open("sqlite", got[19][0])
	defer copied.Close()
	if err := copied.QueryRow("SELECT value FROM settings WHERE key = 'attempt'").Scan(&attempt); err != nil || attempt != "4" {
		t.Fatalf("the kept copy is from attempt %q, %v", attempt, err)
	}
}

func TestAStoppedBackupLeavesNoUsableName(t *testing.T) {
	database, path := backupFixture(t)
	dir := backupDir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	half := filepath.Join(dir, "unfinished-1.db")
	if err := os.WriteFile(half, []byte("SQLite format 3\x00 and no more"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := backupsOf(dir); len(got) != 0 {
		t.Fatalf("half a copy counts as a backup: %v", got)
	}
	if checkBackup(t.Context(), half, 21) == nil {
		t.Fatal("half a copy passes the check")
	}
	made, err := Backup(t.Context(), database, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := namesIn(t, dir); len(got) != 1 || got[0] != filepath.Base(made) {
		t.Fatalf("files = %v", got)
	}
}

func TestAFailedBackupSaysWhatItNeeds(t *testing.T) {
	database, path := backupFixture(t)
	dir := backupDir(path)
	// A folder in the way of the copy fails like a full disk does.
	blocked := filepath.Join(dir, "unfinished-"+strconv.Itoa(os.Getpid())+".db")
	if err := os.MkdirAll(filepath.Join(blocked, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unfinished-7.db-journal"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Backup(t.Context(), database, path)
	if err == nil || !strings.Contains(err.Error(), "MB of free space") {
		t.Fatalf("error = %v", err)
	}
	PruneBackups(path)
	if got := namesIn(t, dir); len(got) != 1 || got[0] != filepath.Base(blocked) {
		t.Fatalf("left behind: %v", got)
	}
}

func TestPruneLeavesOtherFilesAlone(t *testing.T) {
	_, path := backupFixture(t)
	dir := backupDir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mine.db", "docked-v1-1.db", "docked-v2-1.db", "docked-v3-1.db", "docked-v10-1.db", "docked-v10-2.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	PruneBackups(path)
	got := namesIn(t, dir)
	want := []string{"docked-v10-2.db", "docked-v2-1.db", "docked-v3-1.db", "mine.db"}
	if len(got) != len(want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("files = %v, want %v", got, want)
		}
	}
}
