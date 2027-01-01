package db

// OAuth data layer ported from Node's db/oauth.js: CSRF/PKCE state storage
// for the SSO redirect flow. What people are connected to is in
// ssoConnections.go.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// OAuthStateRow is the ephemeral state record consumed on callback.
type OAuthStateRow struct {
	CodeVerifier string
	Nonce        string
	RedirectURI  sql.NullString
	ProviderName sql.NullString
	// ProviderID is the row of the provider, 0 for the one in the environment.
	ProviderID int64
	// LinkUserID is set when a signed-in user is connecting their account.
	LinkUserID sql.NullInt64
	// LinkTokenVersion is the token version that user had. It has changed when
	// their sessions were ended meanwhile.
	LinkTokenVersion sql.NullInt64
}

// CreateOAuthState stores the state + PKCE verifier + nonce for a pending
// SSO login (single-use; consumed by ConsumeOAuthState).
func CreateOAuthState(ctx context.Context, database *sql.DB, state, codeVerifier, nonce string, redirectURI *string, provider ProviderRef) error {
	return createOAuthState(ctx, database, state, codeVerifier, nonce, redirectURI, provider, nil, nil)
}

// CreateOAuthLinkState stores a pending redirect for a signed-in user who is
// connecting their account to a provider.
func CreateOAuthLinkState(ctx context.Context, database *sql.DB, state, codeVerifier, nonce string, redirectURI *string, provider ProviderRef, userID, tokenVersion int64) error {
	return createOAuthState(ctx, database, state, codeVerifier, nonce, redirectURI, provider, &userID, &tokenVersion)
}

func createOAuthState(ctx context.Context, database *sql.DB, state, codeVerifier, nonce string, redirectURI *string, provider ProviderRef, linkUserID, linkTokenVersion *int64) error {
	_, err := database.ExecContext(ctx,
		`INSERT INTO oauth_states (state, code_verifier, nonce, redirect_uri, provider_name, provider_id, link_user_id, link_token_version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		state, codeVerifier, nonce, redirectURI, provider.Name, provider.ID, linkUserID, linkTokenVersion)
	if err != nil {
		return fmt.Errorf("create oauth state: %w", err)
	}
	return nil
}

// ConsumeOAuthState deletes and returns a state record atomically (single
// use). Returns nil when the state is unknown or older than 10 minutes
// (mirrors Node's expiry window: expired rows are deleted and treated as
// invalid). The DELETE ... RETURNING form is what makes it single-use:
// concurrent callbacks carrying the same CSRF state race, and only one of
// them receives the row — the old SELECT-then-DELETE pair let both pass.
func ConsumeOAuthState(ctx context.Context, database *sql.DB, state string) (*OAuthStateRow, error) {
	var r OAuthStateRow
	var createdAt string
	err := database.QueryRowContext(ctx,
		`DELETE FROM oauth_states WHERE state = ?
		 RETURNING code_verifier, nonce, redirect_uri, provider_name, COALESCE(provider_id, 0), link_user_id, link_token_version, created_at`, state).
		Scan(&r.CodeVerifier, &r.Nonce, &r.RedirectURI, &r.ProviderName, &r.ProviderID, &r.LinkUserID, &r.LinkTokenVersion, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("consume oauth state: %w", err)
	}

	created, perr := ParseSQLiteTime(createdAt)
	if perr == nil && time.Since(created) > 10*time.Minute {
		// Expired: the atomic DELETE already removed the row.
		return nil, nil
	}
	return &r, nil
}

// CleanExpiredOAuthStates deletes state rows older than 10 minutes and
// returns the number removed (Node's hourly maintenance task).
func CleanExpiredOAuthStates(ctx context.Context, database *sql.DB) (int64, error) {
	res, err := database.ExecContext(ctx,
		"DELETE FROM oauth_states WHERE created_at < datetime('now', '-10 minutes')")
	if err != nil {
		return 0, fmt.Errorf("clean expired oauth states: %w", err)
	}
	return res.RowsAffected()
}

func scanUserRow(scan func(dest ...any) error) (*UserRow, error) {
	var u UserRow
	err := scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role,
		&u.PasswordChanged, &u.InstanceAdmin, &u.Email, &u.LastLogin, &u.CreatedAt, &u.UpdatedAt,
		&u.TokenVersion, &u.Name, &u.Disabled)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// NormalizeIssuer writes the address of a provider one way, so a trailing slash
// or the discovery path does not make it another provider.
func NormalizeIssuer(issuer string) string {
	issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	issuer = strings.TrimSuffix(issuer, "/.well-known/openid-configuration")
	return strings.TrimRight(issuer, "/")
}

// GetUserByEmail finds a user by email address (SSO account-linking lookup).
func GetUserByEmail(ctx context.Context, database *sql.DB, email string) (*UserRow, error) {
	row := database.QueryRowContext(ctx,
		"SELECT "+userCols+" FROM users WHERE email = ?", email)
	u, err := scanUserRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get user by email: %w", err)
	}
	return u, nil
}
