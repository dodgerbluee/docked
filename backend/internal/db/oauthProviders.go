package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// OAuthProviderRow mirrors a row of the oauth_providers table
// (admin-managed runtime SSO providers).
type OAuthProviderRow struct {
	ID           int64
	Name         string
	DisplayName  string
	ProviderType string
	ClientID     string
	ClientSecret string
	IssuerURL    string
	Scopes       string
	AutoRegister int
	DefaultRole  string
	Enabled      int
	CreatedAt    string
	UpdatedAt    string
}

const oauthProviderCols = `id, name, display_name, provider_type, client_id, client_secret,
	issuer_url, scopes, auto_register, default_role, enabled, created_at, updated_at`

func scanOAuthProvider(scan func(dest ...any) error) (*OAuthProviderRow, error) {
	var r OAuthProviderRow
	err := scan(&r.ID, &r.Name, &r.DisplayName, &r.ProviderType, &r.ClientID, sealed{&r.ClientSecret},
		&r.IssuerURL, &r.Scopes, &r.AutoRegister, &r.DefaultRole, &r.Enabled, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func GetAllOAuthProviders(ctx context.Context, database *sql.DB) ([]OAuthProviderRow, error) {
	rows, err := database.QueryContext(ctx, "SELECT "+oauthProviderCols+" FROM oauth_providers ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("get all oauth providers: %w", err)
	}
	defer rows.Close()

	var result []OAuthProviderRow
	for rows.Next() {
		r, err := scanOAuthProvider(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan oauth provider: %w", err)
		}
		result = append(result, *r)
	}
	return result, rows.Err()
}

// GetEnabledOAuthProviders returns enabled providers in the order they were
// added.
func GetEnabledOAuthProviders(ctx context.Context, database *sql.DB) ([]OAuthProviderRow, error) {
	rows, err := database.QueryContext(ctx,
		"SELECT "+oauthProviderCols+" FROM oauth_providers WHERE enabled = 1 ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("get enabled oauth providers: %w", err)
	}
	defer rows.Close()

	var result []OAuthProviderRow
	for rows.Next() {
		r, err := scanOAuthProvider(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan oauth provider: %w", err)
		}
		result = append(result, *r)
	}
	return result, rows.Err()
}

func GetOAuthProviderByName(ctx context.Context, database *sql.DB, name string) (*OAuthProviderRow, error) {
	row := database.QueryRowContext(ctx,
		"SELECT "+oauthProviderCols+" FROM oauth_providers WHERE name = ?", name)
	r, err := scanOAuthProvider(row.Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get oauth provider by name: %w", err)
	}
	return r, nil
}

func GetOAuthProviderByID(ctx context.Context, database *sql.DB, id int64) (*OAuthProviderRow, error) {
	row := database.QueryRowContext(ctx,
		"SELECT "+oauthProviderCols+" FROM oauth_providers WHERE id = ?", id)
	r, err := scanOAuthProvider(row.Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get oauth provider by id: %w", err)
	}
	return r, nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// CreateOAuthProvider inserts a provider row and returns its id.
// Defaults mirror Node's createOAuthProvider: scopes "openid,profile,email",
// auto_register 1, default_role "Administrator", enabled 1.
func CreateOAuthProvider(ctx context.Context, database execer, r *OAuthProviderRow) (int64, error) {
	res, err := database.ExecContext(ctx,
		`INSERT INTO oauth_providers
		 (name, display_name, provider_type, client_id, client_secret, issuer_url,
		  scopes, auto_register, default_role, enabled)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, r.DisplayName, r.ProviderType, r.ClientID, sealed{&r.ClientSecret}, r.IssuerURL,
		r.Scopes, r.AutoRegister, r.DefaultRole, r.Enabled)
	if err != nil {
		return 0, fmt.Errorf("create oauth provider: %w", err)
	}
	return res.LastInsertId()
}

var (
	// ErrNoAdminLeft refuses a change after which no instance admin could sign in.
	ErrNoAdminLeft = errors.New("No instance admin has a password, so nobody could manage Docked after this change. Set a password for an instance admin first.")
	// ErrOwnWayIn refuses a change after which the admin who makes it could not
	// sign in.
	ErrOwnWayIn = errors.New("This is your only way to sign in. Ask another instance admin to set a password for you first.")
	// ErrWhichProvider asks what a changed provider has to do with the accounts
	// connected under its name.
	ErrWhichProvider = errors.New("Accounts are connected under this name. Say whether this is the same provider at a new address or a different provider")
	// ErrButtonTaken keeps two buttons on the sign-in page apart.
	ErrButtonTaken   = errors.New("Another provider has that name on its button. Choose another name.")
	errManyProviders = errors.New("The accounts under this name were connected to more than one provider, so they cannot all belong to this one. Choose a different provider.")
)

// EnvProvider is the provider set in the environment, empty when there is none.
// A saved one with the same name replaces it.
type EnvProvider struct{ Name, DisplayName, ClientID, IssuerURL string }

// changeProviders runs a change to the saved providers in one transaction. It is
// refused when it takes the last way in from the instance admins, or from the
// one who makes it (by, 0 for nobody).
func changeProviders(ctx context.Context, database *sql.DB, by int64, env EnvProvider, change func(*sql.Tx) error) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	// A write first, so nobody connects between the checks and the change.
	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_states WHERE created_at < datetime('now', '-10 minutes')"); err != nil {
		return fmt.Errorf("change sign-in providers: %w", err)
	}
	before, err := adminsWhoCanSignIn(ctx, tx, env)
	if err != nil {
		return err
	}
	if err := change(tx); err != nil {
		return err
	}
	after, err := adminsWhoCanSignIn(ctx, tx, env)
	if err != nil {
		return err
	}
	if len(before) > 0 && len(after) == 0 {
		return ErrNoAdminLeft
	}
	if before[by] && !after[by] {
		return ErrOwnWayIn
	}
	return tx.Commit()
}

// adminsWhoCanSignIn lists the enabled instance admins with a password or a
// connection to a provider that works.
func adminsWhoCanSignIn(ctx context.Context, tx *sql.Tx, env EnvProvider) (map[int64]bool, error) {
	providers, err := providersInUse(ctx, tx, env, 0)
	if err != nil {
		return nil, err
	}
	in, err := whoCanSignIn(ctx, tx, providers, false)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM users WHERE instance_admin = 1 AND disabled = 0")
	if err != nil {
		return nil, fmt.Errorf("check instance admins: %w", err)
	}
	defer rows.Close()
	admins := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("check instance admins: %w", err)
		}
		if in[id] {
			admins[id] = true
		}
	}
	return admins, rows.Err()
}

// requireOwnButton refuses a name on the button that another provider has.
func requireOwnButton(ctx context.Context, tx *sql.Tx, env EnvProvider, id int64, displayName string) error {
	providers, err := providersInUse(ctx, tx, env, id)
	if err != nil {
		return err
	}
	// The one that was left out may stand in for the one in the environment.
	var name string
	if err := tx.QueryRowContext(ctx, "SELECT name FROM oauth_providers WHERE id = ?", id).Scan(&name); err != nil {
		return fmt.Errorf("check the name on the button: %w", err)
	}
	for _, p := range providers {
		if !(p.ID == 0 && p.Name == name) && strings.EqualFold(strings.TrimSpace(p.displayName), strings.TrimSpace(displayName)) {
			return ErrButtonTaken
		}
	}
	return nil
}

// moveError explains why accounts cannot move to an address: somebody there has
// the same id already.
func moveError(err error) error {
	if isUnique(err) {
		return errManyProviders
	}
	return fmt.Errorf("move identities to the new address: %w", err)
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

// nameProvider makes the name of a new provider, which links refer to, from the
// one on its button. A provider that was set in the environment and is now saved
// keeps its name, and so the accounts connected to it: with another they would
// lose their way in. While it is still set there, it is the same one only when
// the client is the same too.
func nameProvider(ctx context.Context, tx *sql.Tx, env EnvProvider, r *OAuthProviderRow) (string, error) {
	issuer := NormalizeIssuer(r.IssuerURL)
	sameAsEnv := NormalizeIssuer(env.IssuerURL) == issuer && env.ClientID == r.ClientID
	var name string
	err := tx.QueryRowContext(ctx, `SELECT env_provider FROM sso_connections
		WHERE issuer = ?1 AND env_provider IS NOT NULL AND env_provider NOT IN (SELECT name FROM oauth_providers)
		  AND (env_provider != ?2 OR ?3)
		GROUP BY env_provider ORDER BY COUNT(*) DESC, env_provider LIMIT 1`, issuer, env.Name, sameAsEnv).Scan(&name)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return name, err
	}
	base := strings.Trim(notInName.ReplaceAllString(strings.ToLower(r.DisplayName), "-"), "-")
	if len(base) > 40 {
		base = strings.TrimRight(base[:40], "-")
	}
	if base == "" {
		base = "sso"
	}
	name = base
	for n := 2; ; n++ {
		var taken bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM oauth_providers WHERE name = ?)", name).Scan(&taken); err != nil {
			return name, err
		}
		if !taken && (name != env.Name || sameAsEnv) {
			return name, nil
		}
		name = fmt.Sprintf("%s-%d", base, n)
	}
}

// AddOAuthProvider saves a new provider. Without a name it gets one, which r has
// afterwards, also when this fails. Accounts may be connected under its name to
// the provider set in the environment, which it replaces. Unless that one had
// the same address, same has to say whether this is the same provider; nil
// returns ErrWhichProvider.
func AddOAuthProvider(ctx context.Context, database *sql.DB, by int64, r *OAuthProviderRow, same *bool, env EnvProvider) error {
	return changeProviders(ctx, database, by, env, func(tx *sql.Tx) error {
		if r.Name == "" {
			var err error
			if r.Name, err = nameProvider(ctx, tx, env, r); err != nil {
				return fmt.Errorf("name the provider: %w", err)
			}
		}
		to := NormalizeIssuer(r.IssuerURL)
		var here, unrecorded, elsewhere int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN issuer = ?1 THEN 1 END),
			COUNT(CASE WHEN issuer = '' THEN 1 END),
			COUNT(DISTINCT CASE WHEN issuer NOT IN (?1, '') THEN issuer END)
			FROM sso_connections WHERE env_provider = ?2`, to, r.Name).Scan(&here, &unrecorded, &elsewhere); err != nil {
			return fmt.Errorf("count connected accounts: %w", err)
		}
		// Those at this address are this provider's. The others stay with the one
		// in the environment unless it is the same.
		taken := "issuer = ?"
		if unrecorded > 0 || elsewhere > 0 {
			if same == nil {
				return ErrWhichProvider
			}
			if *same {
				if elsewhere > 1 || (elsewhere == 1 && here > 0) {
					return errManyProviders
				}
				taken = "? IS NOT NULL"
			}
		}
		id, err := CreateOAuthProvider(ctx, tx, r)
		if err != nil {
			return err
		}
		if err := requireOwnButton(ctx, tx, env, id, r.DisplayName); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE sso_connections SET provider_id = ?, env_provider = NULL, issuer = ? WHERE env_provider = ? AND "+taken,
			id, to, r.Name, to); err != nil {
			return moveError(err)
		}
		return forgetUnfinished(ctx, tx, r.Name)
	})
}

// forgetUnfinished ends the sign-ins and connections that are on their way back
// from a provider, or wait for the password of an account.
func forgetUnfinished(ctx context.Context, tx *sql.Tx, name string) error {
	for _, stmt := range []string{
		"DELETE FROM oauth_states WHERE provider_name = ?",
		"DELETE FROM oauth_pending_links WHERE provider = ?",
	} {
		if _, err := tx.ExecContext(ctx, stmt, name); err != nil {
			return fmt.Errorf("forget unfinished sign-ins: %w", err)
		}
	}
	return nil
}

// ChangeOAuthProvider applies updates to a provider. With a new issuer address,
// same says that the provider only moved: everyone connected to it stays
// connected. Otherwise the address belongs to a different provider, whose
// identities have nothing to do with the old ones, so the old connections stop
// working. nil returns ErrWhichProvider when accounts are connected.
func ChangeOAuthProvider(ctx context.Context, database *sql.DB, by int64, old *OAuthProviderRow, updates map[string]any, same *bool, env EnvProvider) error {
	return changeProviders(ctx, database, by, env, func(tx *sql.Tx) error {
		from := NormalizeIssuer(old.IssuerURL)
		if address, ok := updates["issuer_url"].(string); ok && NormalizeIssuer(address) != from {
			to := NormalizeIssuer(address)
			var links int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sso_connections WHERE provider_id = ?", old.ID).Scan(&links); err != nil {
				return fmt.Errorf("count connected accounts: %w", err)
			}
			if links > 0 && same == nil {
				return ErrWhichProvider
			}
			keep := from
			if same != nil && *same {
				keep = to
			}
			if _, err := tx.ExecContext(ctx, "UPDATE sso_connections SET issuer = ? WHERE provider_id = ? AND issuer IN (?, '')", keep, old.ID, from); err != nil {
				return moveError(err)
			}
			if err := forgetUnfinished(ctx, tx, old.Name); err != nil {
				return err
			}
		}
		if _, err := updateOAuthProvider(ctx, tx, old.ID, updates); err != nil {
			return err
		}
		if button, ok := updates["display_name"].(string); ok && button != old.DisplayName {
			return requireOwnButton(ctx, tx, env, old.ID, button)
		}
		return nil
	})
}

// RemoveOAuthProvider deletes a provider with everyone's connection to it and
// everything that is on its way back from it, and returns how many connections
// that were. Adding the same provider again connects nobody.
func RemoveOAuthProvider(ctx context.Context, database *sql.DB, by int64, old *OAuthProviderRow, env EnvProvider) (deleted int64, err error) {
	err = changeProviders(ctx, database, by, env, func(tx *sql.Tx) error {
		// Foreign keys may not be enforced (see ForeignKeysSound).
		res, err := tx.ExecContext(ctx, "DELETE FROM sso_connections WHERE provider_id = ?", old.ID)
		if err != nil {
			return fmt.Errorf("delete connections: %w", err)
		}
		if deleted, err = res.RowsAffected(); err != nil {
			return fmt.Errorf("delete connections: %w", err)
		}
		if err := forgetUnfinished(ctx, tx, old.Name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_providers WHERE id = ?", old.ID); err != nil {
			return fmt.Errorf("delete oauth provider: %w", err)
		}
		return nil
	})
	return deleted, err
}

func updateOAuthProvider(ctx context.Context, database execer, id int64, updates map[string]any) (int, error) {
	if len(updates) == 0 {
		return 0, nil
	}
	sets := make([]string, 0, len(updates))
	args := make([]any, 0, len(updates)+1)
	for col, val := range updates {
		if v, ok := val.(string); ok && col == "client_secret" {
			val = sealed{&v}
		}
		sets = append(sets, col+" = ?")
		args = append(args, val)
	}
	sets = append(sets, "updated_at = CURRENT_TIMESTAMP")
	args = append(args, id)
	res, err := database.ExecContext(ctx,
		"UPDATE oauth_providers SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		return 0, fmt.Errorf("update oauth provider: %w", err)
	}
	changes, err := res.RowsAffected()
	return int(changes), err
}
