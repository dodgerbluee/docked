package db

// OAuth data layer ported from Node's db/oauth.js: CSRF/PKCE state storage
// for the SSO redirect flow plus user lookup, creation, and account linking
// against the users table's oauth_provider columns (migration 0003).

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
	// LinkUserID is set when a signed-in user is connecting their account.
	LinkUserID sql.NullInt64
	// LinkTokenVersion is the token version that user had. It has changed when
	// their sessions were ended meanwhile.
	LinkTokenVersion sql.NullInt64
}

// CreateOAuthState stores the state + PKCE verifier + nonce for a pending
// SSO login (single-use; consumed by ConsumeOAuthState).
func CreateOAuthState(ctx context.Context, database *sql.DB, state, codeVerifier, nonce string, redirectURI, providerName *string) error {
	return createOAuthState(ctx, database, state, codeVerifier, nonce, redirectURI, providerName, nil, nil)
}

// CreateOAuthLinkState stores a pending redirect for a signed-in user who is
// connecting their account to a provider.
func CreateOAuthLinkState(ctx context.Context, database *sql.DB, state, codeVerifier, nonce string, redirectURI, providerName *string, userID, tokenVersion int64) error {
	return createOAuthState(ctx, database, state, codeVerifier, nonce, redirectURI, providerName, &userID, &tokenVersion)
}

func createOAuthState(ctx context.Context, database *sql.DB, state, codeVerifier, nonce string, redirectURI, providerName *string, linkUserID, linkTokenVersion *int64) error {
	_, err := database.ExecContext(ctx,
		`INSERT INTO oauth_states (state, code_verifier, nonce, redirect_uri, provider_name, link_user_id, link_token_version)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		state, codeVerifier, nonce, redirectURI, providerName, linkUserID, linkTokenVersion)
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
		 RETURNING code_verifier, nonce, redirect_uri, provider_name, link_user_id, link_token_version, created_at`, state).
		Scan(&r.CodeVerifier, &r.Nonce, &r.RedirectURI, &r.ProviderName, &r.LinkUserID, &r.LinkTokenVersion, &createdAt)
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
		&u.OAuthProvider, &u.OAuthProviderID, &u.TokenVersion, &u.Name, &u.Disabled)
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

// GetUserByOAuthID finds the user linked to an identity: a subject is unique
// only at its issuer. A link from before issuers were recorded is accepted and
// given the issuer it was used with, so that happens once.
func GetUserByOAuthID(ctx context.Context, database *sql.DB, provider, issuer, providerID string) (*UserRow, error) {
	issuer = NormalizeIssuer(issuer)
	row := database.QueryRowContext(ctx,
		"SELECT "+userCols+` FROM users WHERE oauth_provider = ? AND oauth_provider_id = ?
		   AND (oauth_issuer = ? OR oauth_issuer IS NULL)
		 ORDER BY oauth_issuer IS NULL LIMIT 1`,
		provider, providerID, issuer)
	u, err := scanUserRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get user by oauth id: %w", err)
	}
	if _, err := database.ExecContext(ctx,
		"UPDATE users SET oauth_issuer = ? WHERE id = ? AND oauth_issuer IS NULL", issuer, u.ID); err != nil {
		return nil, fmt.Errorf("record the issuer of an identity: %w", err)
	}
	return u, nil
}

// SetMissingIssuers records the issuer of a provider for its links that have
// none. The provider set in the environment is not in the database, so its links
// are filled at startup.
func SetMissingIssuers(ctx context.Context, database *sql.DB, provider, issuer string) error {
	return setMissingIssuers(ctx, database, provider, issuer)
}

func setMissingIssuers(ctx context.Context, database execer, provider, issuer string) error {
	_, err := database.ExecContext(ctx,
		"UPDATE users SET oauth_issuer = ? WHERE oauth_provider = ? AND oauth_issuer IS NULL",
		NormalizeIssuer(issuer), provider)
	return err
}

// MoveIssuer keeps the links of a provider that has a new address. It returns
// how many it changed.
func MoveIssuer(ctx context.Context, database *sql.DB, provider, from, to string) (int64, error) {
	res, err := database.ExecContext(ctx, moveIssuer, NormalizeIssuer(to), provider, NormalizeIssuer(from))
	if err != nil {
		return 0, fmt.Errorf("move identities to the new address: %w", err)
	}
	return res.RowsAffected()
}

const moveIssuer = `UPDATE users SET oauth_issuer = ?
	WHERE oauth_provider = ? AND (oauth_issuer = ? OR oauth_issuer IS NULL)`

// CountOtherIssuers counts the links of a provider that belong to another
// issuer than the given one.
func CountOtherIssuers(ctx context.Context, database *sql.DB, provider, issuer string) (n int, err error) {
	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE oauth_provider = ? AND oauth_issuer IS NOT NULL AND oauth_issuer != ?",
		provider, NormalizeIssuer(issuer)).Scan(&n)
	return n, err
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

// CreateOAuthUser inserts a password-less OAuth user (password_changed 0) and
// returns the new id plus whether it became the instance admin. The first-user
// privilege is decided INSIDE the insert statement (same atomic
// INSERT...SELECT pattern as RegisterUser): a separate GetUserCount check
// raced, letting two concurrent first logins both mint instance_admin=1.
func CreateOAuthUser(ctx context.Context, database *sql.DB, username string, email *string,
	oauthProvider, issuer, oauthProviderID, role string) (int64, bool, error) {
	const stmt = `INSERT INTO users (username, password_hash, email, role, password_changed, instance_admin, oauth_provider, oauth_provider_id, oauth_issuer)
		SELECT ?, NULL, ?, ?, 0,
			CASE WHEN (SELECT COUNT(*) FROM users) = 0 THEN 1 ELSE 0 END,
			?, ?, ?
		RETURNING id, instance_admin`

	var id int64
	var admin int
	for attempt := 0; ; attempt++ {
		err := database.QueryRowContext(ctx, stmt, username, email, role, oauthProvider, oauthProviderID, NormalizeIssuer(issuer)).
			Scan(&id, &admin)
		if err == nil {
			return id, admin == 1, nil
		}
		if !isBusy(err) || attempt >= 20 {
			return 0, false, fmt.Errorf("create oauth user: %w", err)
		}
		select {
		case <-ctx.Done():
			return 0, false, fmt.Errorf("create oauth user: %w", ctx.Err())
		case <-time.After(time.Duration(5*(1<<min(attempt, 5))) * time.Millisecond):
		}
	}
}

// LinkOAuthToUser attaches a provider identity to an existing user. It fails
// when the account is gone or disabled, or its sessions ended since tokenVersion.
func LinkOAuthToUser(ctx context.Context, database *sql.DB, userID, tokenVersion int64, provider, issuer, providerID string) error {
	res, err := database.ExecContext(ctx,
		"UPDATE users SET oauth_provider = ?, oauth_provider_id = ?, oauth_issuer = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND token_version = ? AND disabled = 0",
		provider, providerID, NormalizeIssuer(issuer), userID, tokenVersion)
	if err != nil {
		return fmt.Errorf("link oauth to user: %w", err)
	}
	changes, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("link oauth to user: %w", err)
	}
	if changes == 0 {
		return errors.New("User not found")
	}
	return nil
}

// UnlinkOAuthByAdmin removes the provider identity of a user who has a password,
// ends their sessions and forgets their unfinished connections and where they
// signed in from. Their rights are the same, so runner codes stay. It reports
// false when there was nothing to remove.
func UnlinkOAuthByAdmin(ctx context.Context, database *sql.DB, userID int64) (bool, error) {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	done, err := unlinkOAuth(ctx, tx, userID)
	if err != nil || !done {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE users SET token_version = token_version + 1 WHERE id = ?", userID); err != nil {
		return false, fmt.Errorf("end the sessions of an account: %w", err)
	}
	if err := forgetSignIns(ctx, tx, userID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// UnlinkOAuth removes the provider identity from a user who can still sign in
// with a password. It reports false when there was nothing to remove.
func UnlinkOAuth(ctx context.Context, database *sql.DB, userID int64) (bool, error) {
	return unlinkOAuth(ctx, database, userID)
}

func unlinkOAuth(ctx context.Context, database execer, userID int64) (bool, error) {
	res, err := database.ExecContext(ctx,
		`UPDATE users SET oauth_provider = NULL, oauth_provider_id = NULL, oauth_issuer = NULL, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND COALESCE(oauth_provider, '') != '' AND COALESCE(password_hash, '') != ''`, userID)
	if err != nil {
		return false, fmt.Errorf("unlink oauth: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
