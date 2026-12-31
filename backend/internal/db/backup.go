package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// backupVersionsKept is how many schema versions keep their copy.
const backupVersionsKept = 3

// backupName is docked-v<schema version>-<time>.db, so names sort by age
// within one version.
var backupName = regexp.MustCompile(`^docked-v(\d+)-[0-9.-]+\.db$`)

func backupDir(dbPath string) string { return filepath.Join(filepath.Dir(dbPath), "backups") }

// Backup writes a checked copy of the database to the backups folder beside it.
// A copy gets its name only when it is complete, so every file with such a name
// can be restored.
//
// It never removes the first copy of a schema version: an upgrade that fails and
// is tried again at every restart must not push out the good one. PruneBackups
// tidies up after a start that worked.
func Backup(ctx context.Context, database *sql.DB, dbPath string) (string, error) {
	dir := backupDir(dbPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create the backups folder: %w", err)
	}
	removeUnfinished(dir)

	version, err := currentSchema(ctx, database)
	if err != nil {
		return "", err
	}
	tmp := filepath.Join(dir, "unfinished-"+strconv.Itoa(os.Getpid())+".db")
	defer removeUnfinished(dir) // also the journal SQLite keeps beside the copy
	if _, err := database.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return "", fmt.Errorf("back up the database to %s, which needs %s: %w", dir, spaceNeeded(dbPath), err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return "", fmt.Errorf("protect the backup: %w", err)
	}
	if err := checkBackup(ctx, tmp, version); err != nil {
		return "", fmt.Errorf("check the backup: %w", err)
	}
	if err := syncPath(tmp); err != nil {
		return "", fmt.Errorf("save the backup: %w", err)
	}

	copies := backupsOf(dir)[version]
	for _, c := range copies {
		if sameFile(c, tmp) {
			slog.Info("the database is backed up already", "path", c)
			return c, nil
		}
	}
	path := filepath.Join(dir, fmt.Sprintf("docked-v%d-%s.db", version, time.Now().UTC().Format("20060102-150405.000")))
	if err := os.Rename(tmp, path); err != nil {
		return "", fmt.Errorf("save the backup: %w", err)
	}
	if err := syncPath(dir); err != nil {
		slog.Debug("could not sync the backups folder", "error", err.Error())
	}
	slog.Info("database backed up", "path", path)
	// Between the first copy and this one there is nothing worth the space.
	if len(copies) > 1 {
		removeBackups(copies[1:])
	}
	return path, nil
}

// spaceNeeded describes the free space an upgrade needs: one copy that stays and,
// for a moment, two more while the database is rewritten without old credentials.
func spaceNeeded(dbPath string) string {
	var size int64
	for _, f := range []string{dbPath, dbPath + "-wal"} {
		if info, err := os.Stat(f); err == nil {
			size += info.Size()
		}
	}
	const mb = 1 << 20
	return fmt.Sprintf("about %d MB of free space (three times the database)", (3*size+mb-1)/mb)
}

// removeUnfinished deletes what a copy that did not get its name left behind,
// also one of an earlier start that was stopped.
func removeUnfinished(dir string) {
	stale, _ := filepath.Glob(filepath.Join(dir, "unfinished-*"))
	for _, f := range stale {
		_ = os.Remove(f)
	}
}

// PruneBackups keeps the newest copy of each of the last schema versions. Call
// it only after the server has started.
func PruneBackups(dbPath string) {
	removeUnfinished(backupDir(dbPath))
	all := backupsOf(backupDir(dbPath))
	versions := make([]int, 0, len(all))
	for v, copies := range all {
		versions = append(versions, v)
		removeBackups(copies[:len(copies)-1])
	}
	slices.Sort(versions)
	for len(versions) > backupVersionsKept {
		copies := all[versions[0]]
		removeBackups(copies[len(copies)-1:])
		versions = versions[1:]
	}
}

func removeBackups(paths []string) {
	for _, p := range paths {
		if err := os.Remove(p); err != nil {
			slog.Warn("could not remove an old backup", "path", p, "error", err.Error())
		}
	}
}

// backupsOf lists the copies in dir by schema version, oldest first.
func backupsOf(dir string) map[int][]string {
	out := map[int][]string{}
	entries, _ := os.ReadDir(dir) // sorted by name
	for _, e := range entries {
		if m := backupName.FindStringSubmatch(e.Name()); m != nil {
			v, _ := strconv.Atoi(m[1])
			out[v] = append(out[v], filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func checkBackup(ctx context.Context, path string, version int) error {
	// immutable keeps SQLite from putting other files beside the copy.
	copied, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer copied.Close()
	var result string
	if err := copied.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("the copy is damaged: %s", result)
	}
	got, err := currentSchema(ctx, copied)
	if err == nil && got != version {
		err = fmt.Errorf("the copy has schema version %d, the database %d", got, version)
	}
	return err
}

func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func sameFile(a, b string) bool {
	sa, err := fileSum(a)
	if err != nil {
		return false
	}
	sb, err := fileSum(b)
	return err == nil && bytes.Equal(sa, sb)
}

func fileSum(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// currentSchema is 0 for a database without any migration.
func currentSchema(ctx context.Context, database *sql.DB) (int, error) {
	v := 0
	err := database.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&v)
	if err != nil && !isNoSuchTable(err) {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}

// PendingMigrations reports how many migrations an existing database still
// needs. A new, empty database reports 0: there is nothing to back up.
func PendingMigrations(ctx context.Context, database *sql.DB) (int, error) {
	var one int
	err := database.QueryRowContext(ctx,
		"SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'users'").Scan(&one)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("inspect the database: %w", err)
	}
	current, err := currentSchema(ctx, database)
	if err != nil {
		return 0, err
	}
	pending := 0
	for _, m := range migrations {
		if m.version > current {
			pending++
		}
	}
	return pending, nil
}
