package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"

	"github.com/dockedapp/backend/internal/secret"
)

// sealed is a TEXT column that holds a credential for another service. It is
// encrypted when written and decrypted when read. A value that cannot be
// decrypted reads as empty, which every caller already treats as "not set", so
// one lost key asks for the credential again instead of stopping the server.
type sealed struct{ v *string }

func (s sealed) Value() (driver.Value, error) {
	if s.v == nil {
		return nil, nil
	}
	return secret.Seal(*s.v)
}

// Scan implements sql.Scanner.
func (s sealed) Scan(src any) error {
	*s.v = ""
	var raw string
	switch t := src.(type) {
	case nil:
		return nil
	case string:
		raw = t
	case []byte:
		raw = string(t)
	default:
		return fmt.Errorf("scan credential: unexpected type %T", src)
	}
	plain, err := secret.Open(raw)
	if err != nil {
		slog.Error("a saved credential cannot be decrypted; enter it again", "error", err.Error())
		return nil
	}
	*s.v = plain
	return nil
}

// sealedNull is the nullable form of sealed for reads.
type sealedNull struct{ v *sql.NullString }

func (s sealedNull) Scan(src any) error {
	*s.v = sql.NullString{}
	if src == nil {
		return nil
	}
	var plain string
	if err := (sealed{&plain}).Scan(src); err != nil {
		return err
	}
	*s.v = sql.NullString{String: plain, Valid: true}
	return nil
}

// secretColumns lists every column that holds a credential.
var secretColumns = []struct{ table, column string }{
	{"oauth_providers", "client_secret"},
	{"repository_access_tokens", "access_token"},
	{"docker_hub_credentials", "token"},
	{"runners", "api_key"},
	{"discord_webhooks", "webhook_url"},
	{"tracked_apps", "gitlab_token"},
	{"source_instances", "password"},
	{"source_instances", "api_key"},
}

// EncryptSecrets encrypts credentials that an earlier release stored as plain
// text. It is safe to run at every start. before runs once, only when there is
// something to change, so the caller can make a backup first.
func EncryptSecrets(ctx context.Context, database *sql.DB, before func() error) (int, error) {
	if !secret.Enabled() {
		return 0, nil
	}
	type change struct {
		table, column string
		id            int64
		old, sealed   string
	}
	var changes []change
	for _, c := range secretColumns {
		rows, err := database.QueryContext(ctx, fmt.Sprintf(
			"SELECT id, %[1]s FROM %[2]s WHERE %[1]s IS NOT NULL AND %[1]s != ''", c.column, c.table))
		if err != nil {
			if isNoSuchTable(err) {
				continue
			}
			return 0, fmt.Errorf("read %s: %w", c.table, err)
		}
		for rows.Next() {
			ch := change{table: c.table, column: c.column}
			if err := rows.Scan(&ch.id, &ch.old); err != nil {
				rows.Close()
				return 0, fmt.Errorf("read %s: %w", c.table, err)
			}
			if secret.Sealed(ch.old) {
				continue
			}
			if ch.sealed, err = secret.Seal(ch.old); err != nil {
				rows.Close()
				return 0, err
			}
			changes = append(changes, ch)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return 0, fmt.Errorf("read %s: %w", c.table, err)
		}
	}
	if len(changes) == 0 {
		return 0, nil
	}
	if before != nil {
		if err := before(); err != nil {
			return 0, err
		}
	}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	for _, ch := range changes {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(
			"UPDATE %s SET %[2]s = ? WHERE id = ? AND %[2]s = ?", ch.table, ch.column),
			ch.sealed, ch.id, ch.old); err != nil {
			return 0, fmt.Errorf("encrypt %s: %w", ch.table, err)
		}
	}
	return len(changes), tx.Commit()
}

// HasSealedSecrets reports whether any credential is already encrypted.
func HasSealedSecrets(ctx context.Context, database *sql.DB) (bool, error) {
	for _, c := range secretColumns {
		var one int
		err := database.QueryRowContext(ctx, fmt.Sprintf(
			"SELECT 1 FROM %s WHERE %s LIKE 'enc:v1:%%' LIMIT 1", c.table, c.column)).Scan(&one)
		if err == nil {
			return true, nil
		}
		if err != sql.ErrNoRows && !isNoSuchTable(err) {
			return false, err
		}
	}
	return false, nil
}

// CountUnreadableSecrets reports how many saved credentials the current key
// cannot decrypt, of how many encrypted ones.
func CountUnreadableSecrets(ctx context.Context, database *sql.DB) (unreadable, total int, err error) {
	for _, c := range secretColumns {
		rows, err := database.QueryContext(ctx, fmt.Sprintf(
			"SELECT %[1]s FROM %[2]s WHERE %[1]s LIKE 'enc:v1:%%'", c.column, c.table))
		if err != nil {
			if isNoSuchTable(err) {
				continue
			}
			return 0, 0, fmt.Errorf("read %s: %w", c.table, err)
		}
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return 0, 0, fmt.Errorf("read %s: %w", c.table, err)
			}
			total++
			if _, err := secret.Open(raw); err != nil {
				unreadable++
			}
		}
		err = errors.Join(rows.Err(), rows.Close())
		if err != nil {
			return 0, 0, fmt.Errorf("read %s: %w", c.table, err)
		}
	}
	return unreadable, total, nil
}

// scrubbedSetting records that the database file was rewritten after its
// credentials were encrypted.
const scrubbedSetting = "secrets_scrubbed"

// ScrubSecrets rewrites the database file once, so the plain text that was in it
// before the credentials were encrypted is gone from unused pages and from the
// write-ahead log. again repeats it after new plain text was encrypted.
func ScrubSecrets(ctx context.Context, database *sql.DB, again bool) error {
	if !secret.Enabled() {
		return nil
	}
	if done, err := GetSystemSetting(ctx, database, scrubbedSetting); err != nil {
		return err
	} else if done != nil && *done == "true" && !again {
		return nil
	}
	// Until this has worked, the next start tries again.
	if err := SetSystemSetting(ctx, database, scrubbedSetting, "false"); err != nil {
		return err
	}
	if _, err := database.ExecContext(ctx, "VACUUM"); err != nil {
		return fmt.Errorf("rewrite the database: %w", err)
	}
	if err := emptyLog(ctx, database); err != nil {
		return err
	}
	return SetSystemSetting(ctx, database, scrubbedSetting, "true")
}

func emptyLog(ctx context.Context, database *sql.DB) error {
	var busy, frames, moved int
	if err := database.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &moved); err != nil {
		return fmt.Errorf("empty the write-ahead log: %w", err)
	}
	if busy != 0 {
		return errors.New("empty the write-ahead log: the database is in use")
	}
	return nil
}
