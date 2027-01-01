package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/secret"
)

// openDatabase brings the database up to date and opens it for the server, with
// foreign keys enforced. The migrations need them off, so it is opened twice.
func openDatabase(ctx context.Context, path, envProvider string) (*sql.DB, error) {
	database, err := db.Open(path)
	if err != nil {
		return nil, err
	}
	sound := false
	if err = prepareDatabase(ctx, database, path, envProvider); err == nil {
		sound, err = db.ForeignKeysSound(ctx, database)
	}
	if err != nil {
		_ = database.Close()
		return nil, err
	}
	if !sound {
		slog.Warn("the database has rows or tables that point at something missing, so it runs without checking such references, as earlier releases did")
		return database, nil
	}
	if err := database.Close(); err != nil {
		return nil, err
	}
	return db.OpenEnforced(path)
}

// prepareDatabase backs up an existing database that is about to change, runs
// the pending migrations and encrypts credentials that are still plain text.
// envProvider is the single sign-on provider set in the environment, if any.
func prepareDatabase(ctx context.Context, database *sql.DB, path, envProvider string) error {
	backedUp := false
	backup := func() error {
		if backedUp {
			return nil
		}
		if _, err := db.Backup(ctx, database, path); err != nil {
			return fmt.Errorf("nothing was changed, because the database could not be backed up first: %w", err)
		}
		backedUp = true
		return nil
	}

	pending, err := db.PendingMigrations(ctx, database)
	if err != nil {
		return err
	}
	if pending > 0 {
		if err := backup(); err != nil {
			return err
		}
	}
	if err := db.Migrate(ctx, database, envProvider); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	created, err := secret.Load(dir, func() (bool, error) { return db.HasSealedSecrets(ctx, database) })
	if err != nil {
		return err
	}
	unreadable, total, err := db.CountUnreadableSecrets(ctx, database)
	if err != nil {
		return err
	}
	if unreadable > 0 {
		slog.Error("the encryption key is not the one that saved credentials were encrypted with, so they must be entered again; "+
			"to keep them, stop Docked and put the old key back", "unreadable", unreadable, "saved", total,
			"file", filepath.Join(dir, secret.KeyFile), "setting", secret.KeyEnv)
	} else if created {
		slog.Info("created the key that encrypts saved credentials; back it up with the database",
			"file", filepath.Join(dir, secret.KeyFile))
	}
	n, err := db.EncryptSecrets(ctx, database, backup)
	if err != nil {
		return fmt.Errorf("encrypt saved credentials: %w", err)
	}
	if n > 0 {
		slog.Info("encrypted saved credentials", "count", n)
	}
	if err := db.ScrubSecrets(ctx, database, n > 0); err != nil {
		// Everything works; only traces of the old values are left in the file.
		slog.Warn("credentials are encrypted, but the database file could not be cleaned of their old values; the next start tries again",
			"error", err.Error())
	}
	return nil
}
