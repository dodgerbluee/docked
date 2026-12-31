package db

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// backupsKept is how many automatic backups stay in the backups folder.
const backupsKept = 3

// Backup writes a full copy of the database to a backups folder beside it and
// removes the oldest automatic copies. It returns the new file.
func Backup(ctx context.Context, database *sql.DB, dbPath, reason string) (string, error) {
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create the backups folder: %w", err)
	}
	name := fmt.Sprintf("docked-%s-%s.db", time.Now().UTC().Format("20060102-150405.000"), reason)
	path := filepath.Join(dir, name)
	if _, err := database.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("back up the database to %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", fmt.Errorf("protect the backup: %w", err)
	}
	slog.Info("database backed up", "path", path)

	old, _ := filepath.Glob(filepath.Join(dir, "docked-*.db"))
	sort.Strings(old)
	for len(old) > backupsKept {
		if err := os.Remove(old[0]); err != nil {
			slog.Warn("could not remove an old backup", "path", old[0], "error", err.Error())
		}
		old = old[1:]
	}
	return path, nil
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
	current := 0
	if err := database.QueryRowContext(ctx,
		"SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&current); err != nil && !isNoSuchTable(err) {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	pending := 0
	for _, m := range migrations {
		if m.version > current {
			pending++
		}
	}
	return pending, nil
}
