package db

import (
	"context"
	"database/sql"
	"errors"
)

// addressesKept is how many addresses are remembered per account.
const addressesKept = 20

// IsKnownAddress reports whether an account signed in from an address before.
// hash is a keyed hash; the address itself is not stored.
func IsKnownAddress(ctx context.Context, database *sql.DB, userID int64, hash string) (bool, error) {
	var one int
	err := database.QueryRowContext(ctx,
		"SELECT 1 FROM known_addresses WHERE user_id = ? AND address_hash = ?", userID, hash).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// RememberAddress records an address of an account, at most once a day, and
// forgets the oldest ones.
func RememberAddress(ctx context.Context, database *sql.DB, userID int64, hash string) error {
	res, err := database.ExecContext(ctx,
		`INSERT INTO known_addresses (user_id, address_hash) VALUES (?, ?)
		 ON CONFLICT(user_id, address_hash) DO UPDATE SET last_used = CURRENT_TIMESTAMP
		 WHERE last_used < datetime('now', '-1 day')`, userID, hash)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = database.ExecContext(ctx,
		`DELETE FROM known_addresses WHERE user_id = ?1 AND address_hash NOT IN (
		   SELECT address_hash FROM known_addresses WHERE user_id = ?1
		   ORDER BY last_used DESC, rowid DESC LIMIT ?2)`, userID, addressesKept)
	return err
}
