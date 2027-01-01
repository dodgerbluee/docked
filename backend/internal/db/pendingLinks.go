package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Someone who signs in through a provider for the first time may already have an
// account here. Only that account's password connects the two. Until it is
// entered, the identity waits here. Only the browser that signed in knows the
// token, and only the token's hash is stored.

// PendingLinkLifetime is how long an identity waits for the password.
const PendingLinkLifetime = 10 * time.Minute

// ErrPendingLinkGone is the answer for a connection that expired, was used or
// cancelled, or whose account changed in the meantime.
var ErrPendingLinkGone = errors.New("This connection has expired or was already used. Sign in with single sign-on again.")

// PendingLink is an identity waiting to be connected to an account.
type PendingLink struct {
	UserID       int64
	TokenVersion int64
	Provider     ProviderRef
	Subject      string
}

func pendingLinkHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreatePendingLink stores an identity for the browser that holds token. It
// replaces an earlier one of the same identity, so these cannot pile up.
func CreatePendingLink(ctx context.Context, database *sql.DB, token string, l PendingLink) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	issuer := NormalizeIssuer(l.Provider.Issuer)
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM oauth_pending_links WHERE expires_at <= ? OR (COALESCE(provider_id, 0) = ? AND provider = ? AND issuer = ? AND subject = ?)",
		time.Now().Unix(), l.Provider.ID, l.Provider.Name, issuer, l.Subject); err != nil {
		return fmt.Errorf("clear pending connections: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO oauth_pending_links (browser_hash, user_id, token_version, provider_id, provider, issuer, subject, expires_at)
		 VALUES (?, ?, ?, NULLIF(?, 0), ?, ?, ?, ?)`,
		pendingLinkHash(token), l.UserID, l.TokenVersion, l.Provider.ID, l.Provider.Name, issuer, l.Subject,
		time.Now().Add(PendingLinkLifetime).Unix()); err != nil {
		return fmt.Errorf("store a pending connection: %w", err)
	}
	return tx.Commit()
}

// GetPendingLink returns what waits for the browser that holds token, and the
// account it waits for. It is gone once the account is disabled, has no password
// or had its sessions ended.
func GetPendingLink(ctx context.Context, database *sql.DB, token string) (*PendingLink, *UserRow, error) {
	var l PendingLink
	err := database.QueryRowContext(ctx,
		"SELECT user_id, token_version, COALESCE(provider_id, 0), provider, issuer, subject FROM oauth_pending_links WHERE browser_hash = ? AND expires_at > ?",
		pendingLinkHash(token), time.Now().Unix()).Scan(&l.UserID, &l.TokenVersion, &l.Provider.ID, &l.Provider.Name, &l.Provider.Issuer, &l.Subject)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrPendingLinkGone
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read a pending connection: %w", err)
	}
	user, err := GetUserByID(ctx, database, l.UserID)
	if err != nil {
		return nil, nil, err
	}
	if user == nil || user.Disabled == 1 || user.PasswordHash.String == "" || user.TokenVersion != l.TokenVersion {
		return nil, nil, ErrPendingLinkGone
	}
	return &l, user, nil
}

// FinishPendingLink connects the identity. Call it after the password was
// checked. It works once, and not when the account got another identity at that
// provider since, or the provider was removed, turned off or moved.
func FinishPendingLink(ctx context.Context, database *sql.DB, token string) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	var l PendingLink
	err = tx.QueryRowContext(ctx,
		`DELETE FROM oauth_pending_links WHERE browser_hash = ? AND expires_at > ?
		 RETURNING user_id, token_version, COALESCE(provider_id, 0), provider, issuer, subject`,
		pendingLinkHash(token), time.Now().Unix()).Scan(&l.UserID, &l.TokenVersion, &l.Provider.ID, &l.Provider.Name, &l.Provider.Issuer, &l.Subject)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPendingLinkGone
	}
	if err != nil {
		return fmt.Errorf("use a pending connection: %w", err)
	}
	connected, err := isConnected(ctx, tx, l.Provider, l.UserID)
	if err != nil {
		return err
	}
	if connected {
		return ErrPendingLinkGone
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND token_version = ? AND disabled = 0 AND COALESCE(password_hash, '') != ''`,
		l.UserID, l.TokenVersion)
	if err != nil {
		return fmt.Errorf("connect an identity: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrPendingLinkGone
	}
	if err := connect(ctx, tx, l.Provider, l.UserID, l.Subject, true); err != nil {
		return fmt.Errorf("connect an identity: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_pending_links WHERE user_id = ?", l.UserID); err != nil {
		return fmt.Errorf("clear pending connections: %w", err)
	}
	return tx.Commit()
}

// CancelPendingLink forgets what waits for a browser.
func CancelPendingLink(ctx context.Context, database *sql.DB, token string) error {
	_, err := database.ExecContext(ctx, "DELETE FROM oauth_pending_links WHERE browser_hash = ?", pendingLinkHash(token))
	return err
}

// CleanExpiredPendingLinks deletes the ones nobody finished.
func CleanExpiredPendingLinks(ctx context.Context, database *sql.DB) (int64, error) {
	res, err := database.ExecContext(ctx, "DELETE FROM oauth_pending_links WHERE expires_at <= ?", time.Now().Unix())
	if err != nil {
		return 0, fmt.Errorf("clean pending connections: %w", err)
	}
	return res.RowsAffected()
}
