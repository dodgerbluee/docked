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

// prepareDatabase backs up an existing database that is about to change, runs
// the pending migrations and encrypts credentials that are still plain text.
func prepareDatabase(ctx context.Context, database *sql.DB, path string) error {
	backedUp := false
	backup := func(reason string) error {
		if backedUp {
			return nil
		}
		if _, err := db.Backup(ctx, database, path, reason); err != nil {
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
		if err := backup("before-migration"); err != nil {
			return err
		}
	}
	if err := db.Migrate(ctx, database); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	created, err := secret.Load(dir)
	if err != nil {
		return err
	}
	if created {
		lost, err := db.HasSealedSecrets(ctx, database)
		if err != nil {
			return err
		}
		if lost {
			slog.Error("the encryption key is missing, so saved tokens, runner keys and webhooks must be entered again; "+
				"to keep them, stop Docked and put the old key back",
				"file", filepath.Join(dir, secret.KeyFile), "setting", secret.KeyEnv)
		} else {
			slog.Info("created the key that encrypts saved credentials; back it up with the database",
				"file", filepath.Join(dir, secret.KeyFile))
		}
	}
	n, err := db.EncryptSecrets(ctx, database, func() error { return backup("before-encryption") })
	if err != nil {
		return fmt.Errorf("encrypt saved credentials: %w", err)
	}
	if n > 0 {
		slog.Info("encrypted saved credentials", "count", n)
	}
	return nil
}
