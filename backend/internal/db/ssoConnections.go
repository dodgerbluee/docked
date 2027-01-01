package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ProviderRef says which provider an identity comes from: a saved one by its
// row, the one set in the environment by its name, with ID 0. An identity
// belongs to the address it was made at, so that is part of it.
type ProviderRef struct {
	ID     int64
	Name   string
	Issuer string
}

// ofProvider selects the connections of a provider. It takes ref.key(), and is
// what the indexes of the table are made of.
const ofProvider = "COALESCE(provider_id, 0) = ? AND COALESCE(env_provider, '') = ?"

func (r ProviderRef) key() (id int64, envName string) {
	if r.ID != 0 {
		return r.ID, ""
	}
	return 0, r.Name
}

var (
	// ErrProviderGone refuses to finish a sign-in with a provider that was
	// removed, turned off or moved since it started.
	ErrProviderGone = errors.New("That sign-in provider was changed or removed. Sign in again.")
	// ErrIdentityTaken refuses an identity that is connected to another account.
	ErrIdentityTaken = errors.New("That identity already belongs to another account.")
)

type querier interface {
	execer
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// provider is one that exists: a saved one, or the one in the environment.
type provider struct {
	ProviderRef
	displayName string
	enabled     bool
	// usable means that people can sign in with it.
	usable bool
}

// providersInUse lists the providers in the order of their buttons: the one in
// the environment, unless a saved one has its name, then the saved ones as they
// were added. without leaves out one that is about to go.
func providersInUse(ctx context.Context, database querier, env EnvProvider, without int64) ([]provider, error) {
	rows, err := database.QueryContext(ctx, "SELECT "+oauthProviderCols+" FROM oauth_providers WHERE id != ? ORDER BY id", without)
	if err != nil {
		return nil, fmt.Errorf("list sign-in providers: %w", err)
	}
	defer rows.Close()
	var saved []provider
	shadowed := env.Name == ""
	for rows.Next() {
		r, err := scanOAuthProvider(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("list sign-in providers: %w", err)
		}
		shadowed = shadowed || r.Name == env.Name
		p := provider{ProviderRef: ProviderRef{r.ID, r.Name, NormalizeIssuer(r.IssuerURL)}, displayName: r.DisplayName, enabled: r.Enabled == 1}
		p.usable = p.enabled && p.Issuer != "" && r.ClientID != "" && r.ClientSecret != ""
		saved = append(saved, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sign-in providers: %w", err)
	}
	if shadowed {
		return saved, nil
	}
	return append([]provider{{
		ProviderRef: ProviderRef{0, env.Name, NormalizeIssuer(env.IssuerURL)}, displayName: env.DisplayName, enabled: true, usable: true,
	}}, saved...), nil
}

// SSOConnection is a provider that a person can use, or could if it were on.
type SSOConnection struct {
	UserID      int64
	Provider    ProviderRef
	DisplayName string
	Enabled     bool
	// Not valid when it was made before this was recorded.
	ConnectedAt sql.NullString
	// Not valid when it was not used since.
	LastUsedAt sql.NullString
	usable     bool
}

// connections lists those of one person, or of everyone for 0, in the order of
// the providers. One made at an earlier address of its provider is left out:
// the provider does not vouch for it any more.
func connections(ctx context.Context, database querier, providers []provider, userID int64) ([]SSOConnection, error) {
	rows, err := database.QueryContext(ctx, `SELECT user_id, COALESCE(provider_id, 0), COALESCE(env_provider, ''), issuer, connected_at, last_used_at
		FROM sso_connections WHERE ?1 = 0 OR user_id = ?1 ORDER BY user_id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	defer rows.Close()
	type key struct {
		id   int64
		name string
	}
	found := map[key][]SSOConnection{}
	for rows.Next() {
		var k key
		var c SSOConnection
		if err := rows.Scan(&c.UserID, &k.id, &k.name, &c.Provider.Issuer, &c.ConnectedAt, &c.LastUsedAt); err != nil {
			return nil, fmt.Errorf("list connections: %w", err)
		}
		found[k] = append(found[k], c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	var out []SSOConnection
	for _, p := range providers {
		id, name := p.key()
		for _, c := range found[key{id, name}] {
			if c.Provider.Issuer == "" || c.Provider.Issuer == p.Issuer {
				c.Provider, c.DisplayName, c.Enabled, c.usable = p.ProviderRef, p.displayName, p.enabled, p.usable
				out = append(out, c)
			}
		}
	}
	return out, nil
}

// SSOConnections lists what a person is connected to.
func SSOConnections(ctx context.Context, database *sql.DB, env EnvProvider, userID int64) ([]SSOConnection, error) {
	providers, err := providersInUse(ctx, database, env, 0)
	if err != nil {
		return nil, err
	}
	return connections(ctx, database, providers, userID)
}

// ProviderPeople says what removing a provider would do.
type ProviderPeople struct {
	Connected int
	// Stranded is how many of them would have no way to sign in.
	Stranded int
	// PasswordsWork is false when a password would let only instance admins in.
	PasswordsWork bool
}

// PeopleOfProviders reports it for every saved provider. allowPasswords is the
// setting; it only counts while there is a provider to use instead.
func PeopleOfProviders(ctx context.Context, database *sql.DB, env EnvProvider, allowPasswords bool) (map[int64]ProviderPeople, error) {
	all, err := providersInUse(ctx, database, env, 0)
	if err != nil {
		return nil, err
	}
	out := map[int64]ProviderPeople{}
	for _, p := range all {
		if p.ID == 0 {
			continue
		}
		left, err := providersInUse(ctx, database, env, p.ID)
		if err != nil {
			return nil, err
		}
		people := ProviderPeople{PasswordsWork: allowPasswords}
		if !allowPasswords {
			people.PasswordsWork = true
			for _, other := range left {
				people.PasswordsWork = people.PasswordsWork && !other.usable
			}
		}
		connected, err := connections(ctx, database, []provider{p}, 0)
		if err != nil {
			return nil, err
		}
		people.Connected = len(connected)
		if people.Connected > 0 {
			in, err := whoCanSignIn(ctx, database, left, people.PasswordsWork)
			if err != nil {
				return nil, err
			}
			for _, c := range connected {
				if can, enabled := in[c.UserID]; enabled && !can {
					people.Stranded++
				}
			}
		}
		out[p.ID] = people
	}
	return out, nil
}

// whoCanSignIn reports for every account that is not disabled whether it has a
// way in. Instance admins can always use a password.
func whoCanSignIn(ctx context.Context, database querier, providers []provider, passwordsWork bool) (map[int64]bool, error) {
	in := map[int64]bool{}
	rows, err := database.QueryContext(ctx,
		"SELECT id, COALESCE(password_hash, '') != '' AND (instance_admin = 1 OR ?) FROM users WHERE disabled = 0", passwordsWork)
	if err != nil {
		return nil, fmt.Errorf("check who can sign in: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var can bool
		if err := rows.Scan(&id, &can); err != nil {
			return nil, fmt.Errorf("check who can sign in: %w", err)
		}
		in[id] = can
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("check who can sign in: %w", err)
	}
	all, err := connections(ctx, database, providers, 0)
	if err != nil {
		return nil, err
	}
	for _, c := range all {
		if _, enabled := in[c.UserID]; enabled && c.usable {
			in[c.UserID] = true
		}
	}
	return in, nil
}

// GetUserByOAuthID finds the account connected to an identity: a subject means
// something only at its provider and address. A connection from before addresses
// were recorded is accepted and given the one it was used with, so that happens
// once.
func GetUserByOAuthID(ctx context.Context, database *sql.DB, ref ProviderRef, subject string) (*UserRow, error) {
	ref.Issuer = NormalizeIssuer(ref.Issuer)
	id, envName := ref.key()
	var connection, userID int64
	var issuer string
	err := database.QueryRowContext(ctx, `SELECT id, user_id, issuer FROM sso_connections
		WHERE `+ofProvider+` AND issuer IN (?, '') AND subject = ? ORDER BY issuer = '' LIMIT 1`,
		id, envName, ref.Issuer, subject).Scan(&connection, &userID, &issuer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get user by oauth id: %w", err)
	}
	if issuer == "" {
		if _, err := database.ExecContext(ctx,
			"UPDATE sso_connections SET issuer = ? WHERE id = ? AND issuer = ''", ref.Issuer, connection); err != nil {
			return nil, fmt.Errorf("record the issuer of an identity: %w", err)
		}
	}
	return GetUserByID(ctx, database, userID)
}

// IsConnected reports whether an account is connected to a provider at its
// present address. Connections to other providers do not matter, and one from an
// earlier address can never sign in again.
func IsConnected(ctx context.Context, database *sql.DB, ref ProviderRef, userID int64) (bool, error) {
	return isConnected(ctx, database, ref, userID)
}

func isConnected(ctx context.Context, database querier, ref ProviderRef, userID int64) (connected bool, err error) {
	id, envName := ref.key()
	err = database.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sso_connections WHERE "+ofProvider+" AND issuer IN (?, '') AND user_id = ?)",
		id, envName, NormalizeIssuer(ref.Issuer), userID).Scan(&connected)
	return connected, err
}

// RecordSSOSignIn notes when a connection was last used to sign in.
func RecordSSOSignIn(ctx context.Context, database *sql.DB, ref ProviderRef, userID int64) error {
	id, envName := ref.key()
	_, err := database.ExecContext(ctx, "UPDATE sso_connections SET last_used_at = CURRENT_TIMESTAMP WHERE "+ofProvider+" AND user_id = ?", id, envName, userID)
	return err
}

// requireProvider fails unless the provider is still on, at the same address.
// Its removal deletes the connections to it, so none may be added afterwards by
// someone who was on their way back from it.
func requireProvider(ctx context.Context, tx *sql.Tx, ref ProviderRef) error {
	if ref.ID == 0 {
		var replaced bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM oauth_providers WHERE name = ?)", ref.Name).Scan(&replaced); err != nil {
			return fmt.Errorf("check the provider: %w", err)
		}
		if replaced {
			return ErrProviderGone
		}
		return nil
	}
	var issuer string
	err := tx.QueryRowContext(ctx, "SELECT issuer_url FROM oauth_providers WHERE id = ? AND enabled = 1", ref.ID).Scan(&issuer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check the provider: %w", err)
	}
	if err != nil || NormalizeIssuer(issuer) != NormalizeIssuer(ref.Issuer) {
		return ErrProviderGone
	}
	return nil
}

// connect makes an identity the one that an account has at its provider.
func connect(ctx context.Context, tx *sql.Tx, ref ProviderRef, userID int64, subject string, signsIn bool) error {
	id, envName := ref.key()
	if _, err := tx.ExecContext(ctx, "DELETE FROM sso_connections WHERE "+ofProvider+" AND user_id = ?", id, envName, userID); err != nil {
		return err
	}
	return addConnection(ctx, tx, ref, userID, subject, signsIn)
}

func addConnection(ctx context.Context, tx *sql.Tx, ref ProviderRef, userID int64, subject string, signsIn bool) error {
	if err := requireProvider(ctx, tx, ref); err != nil {
		return err
	}
	id, envName := ref.key()
	_, err := tx.ExecContext(ctx, `INSERT INTO sso_connections (user_id, provider_id, env_provider, issuer, subject, connected_at, last_used_at)
		VALUES (?, NULLIF(?, 0), NULLIF(?, ''), ?, ?, CURRENT_TIMESTAMP, CASE WHEN ? THEN CURRENT_TIMESTAMP END)`,
		userID, id, envName, NormalizeIssuer(ref.Issuer), subject, signsIn)
	if isUnique(err) {
		return ErrIdentityTaken
	}
	return err
}

// CreateOAuthUser inserts an account without a password (password_changed 0),
// connected to the identity, and returns the new id plus whether it became the
// instance admin. The first-user privilege is decided INSIDE the insert
// statement (same atomic INSERT...SELECT pattern as RegisterUser): a separate
// GetUserCount check raced, letting two concurrent first logins both mint
// instance_admin=1.
func CreateOAuthUser(ctx context.Context, database *sql.DB, username string, email *string, ref ProviderRef, subject, role string) (int64, bool, error) {
	create := func() (id int64, admin bool, err error) {
		tx, err := database.BeginTx(ctx, nil)
		if err != nil {
			return 0, false, err
		}
		defer tx.Rollback() //nolint:errcheck // no-op after commit
		if err := tx.QueryRowContext(ctx, `INSERT INTO users (username, password_hash, email, role, password_changed, instance_admin)
			SELECT ?, NULL, ?, ?, 0, CASE WHEN (SELECT COUNT(*) FROM users) = 0 THEN 1 ELSE 0 END
			RETURNING id, instance_admin = 1`, username, email, role).Scan(&id, &admin); err != nil {
			return 0, false, err
		}
		if err := addConnection(ctx, tx, ref, id, subject, true); err != nil {
			return 0, false, err
		}
		return id, admin, tx.Commit()
	}
	for attempt := 0; ; attempt++ {
		id, admin, err := create()
		if err == nil {
			return id, admin, nil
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

// LinkOAuthToUser connects an identity to an account, instead of the one it had
// at that provider. It fails when the account is gone or disabled, or its
// sessions ended since tokenVersion. signsIn says that it also signs them in.
func LinkOAuthToUser(ctx context.Context, database *sql.DB, userID, tokenVersion int64, ref ProviderRef, subject string, signsIn bool) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	res, err := tx.ExecContext(ctx,
		"UPDATE users SET updated_at = CURRENT_TIMESTAMP WHERE id = ? AND token_version = ? AND disabled = 0", userID, tokenVersion)
	if err != nil {
		return fmt.Errorf("link oauth to user: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("link oauth to user: %w", err)
	} else if n == 0 {
		return errors.New("User not found")
	}
	if err := connect(ctx, tx, ref, userID, subject, signsIn); err != nil {
		return fmt.Errorf("link oauth to user: %w", err)
	}
	return tx.Commit()
}

// UnlinkOAuthByAdmin removes one connection of a user who has a password, ends
// their sessions and forgets their unfinished connections and where they signed
// in from. Their rights are the same, so runner codes stay. It reports false
// when there was nothing to remove.
func UnlinkOAuthByAdmin(ctx context.Context, database *sql.DB, ref ProviderRef, userID int64) (bool, error) {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	done, err := unlinkOAuth(ctx, tx, ref, userID)
	if err != nil || !done {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE users SET token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?", userID); err != nil {
		return false, fmt.Errorf("end the sessions of an account: %w", err)
	}
	if err := forgetSignIns(ctx, tx, userID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// UnlinkOAuth removes one connection of a user who can still sign in with a
// password. It reports false when there was nothing to remove.
func UnlinkOAuth(ctx context.Context, database *sql.DB, ref ProviderRef, userID int64) (bool, error) {
	return unlinkOAuth(ctx, database, ref, userID)
}

func unlinkOAuth(ctx context.Context, database execer, ref ProviderRef, userID int64) (bool, error) {
	id, envName := ref.key()
	res, err := database.ExecContext(ctx, `DELETE FROM sso_connections WHERE `+ofProvider+` AND user_id = ?
		AND EXISTS (SELECT 1 FROM users WHERE id = user_id AND COALESCE(password_hash, '') != '')`, id, envName, userID)
	if err != nil {
		return false, fmt.Errorf("unlink oauth: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetMissingIssuers records the address of the provider set in the environment
// for its connections that have none.
func SetMissingIssuers(ctx context.Context, database *sql.DB, envName, issuer string) error {
	_, err := database.ExecContext(ctx,
		"UPDATE OR IGNORE sso_connections SET issuer = ? WHERE env_provider = ? AND issuer = ''", NormalizeIssuer(issuer), envName)
	return err
}

// MoveIssuer keeps the connections of the provider set in the environment when
// it has a new address. It returns how many it changed.
func MoveIssuer(ctx context.Context, database *sql.DB, envName, from, to string) (int64, error) {
	res, err := database.ExecContext(ctx,
		"UPDATE sso_connections SET issuer = ? WHERE env_provider = ? AND issuer = ?", NormalizeIssuer(to), envName, NormalizeIssuer(from))
	if err != nil {
		return 0, fmt.Errorf("move identities to the new address: %w", err)
	}
	return res.RowsAffected()
}

// CountOtherIssuers counts the connections of the provider set in the
// environment that belong to another address than the given one.
func CountOtherIssuers(ctx context.Context, database *sql.DB, envName, issuer string) (n int, err error) {
	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sso_connections WHERE env_provider = ? AND issuer NOT IN (?, '')", envName, NormalizeIssuer(issuer)).Scan(&n)
	return n, err
}
