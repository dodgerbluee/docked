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
	rows, err := database.QueryContext(ctx, "SELECT "+oauthProviderCols+" FROM oauth_providers ORDER BY name")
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

// GetEnabledOAuthProviders returns enabled providers ordered by name,
// matching Node's oauthProviders.js query used by the SSO login flow.
func GetEnabledOAuthProviders(ctx context.Context, database *sql.DB) ([]OAuthProviderRow, error) {
	rows, err := database.QueryContext(ctx,
		"SELECT "+oauthProviderCols+" FROM oauth_providers WHERE enabled = 1 ORDER BY name ASC")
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
	// ErrWhichProvider asks what a changed provider has to do with the accounts
	// connected under its name.
	ErrWhichProvider = errors.New("Accounts are connected under this name. Say whether this is the same provider at a new address or a different provider")
	errManyProviders = errors.New("The accounts under this name were connected to more than one provider, so they cannot all belong to this one. Choose a different provider.")
)

// unknownIssuer marks links that never had an issuer, once their name belongs
// to a different provider. It is no address, so no provider matches it.
const unknownIssuer = "unknown"

// EnvProvider is the provider set in the environment. A saved one with the same
// name replaces it.
type EnvProvider struct{ Name, IssuerURL string }

// changeProviders runs a change to the saved providers in one transaction. It is
// refused when it takes the last way in from the instance admins.
func changeProviders(ctx context.Context, database *sql.DB, env EnvProvider, change func(*sql.Tx) error) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	before, err := adminCanSignIn(ctx, tx, env)
	if err != nil {
		return err
	}
	if err := change(tx); err != nil {
		return err
	}
	after, err := adminCanSignIn(ctx, tx, env)
	if err != nil {
		return err
	}
	if before && !after {
		return ErrNoAdminLeft
	}
	return tx.Commit()
}

// adminCanSignIn reports whether an enabled instance admin has a password or an
// identity at a provider that is in use.
func adminCanSignIn(ctx context.Context, tx *sql.Tx, env EnvProvider) (bool, error) {
	issuers := map[string]string{}
	if env.Name != "" {
		issuers[env.Name] = NormalizeIssuer(env.IssuerURL)
	}
	rows, err := tx.QueryContext(ctx, "SELECT name, CASE WHEN enabled = 1 THEN issuer_url ELSE '' END FROM oauth_providers")
	if err != nil {
		return false, fmt.Errorf("check instance admins: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, issuer string
		if err := rows.Scan(&name, &issuer); err != nil {
			return false, fmt.Errorf("check instance admins: %w", err)
		}
		issuers[name] = NormalizeIssuer(issuer)
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("check instance admins: %w", err)
	}

	admins, err := tx.QueryContext(ctx, `SELECT COALESCE(password_hash, '') != '', COALESCE(oauth_provider, ''), COALESCE(oauth_issuer, '')
		FROM users WHERE instance_admin = 1 AND disabled = 0`)
	if err != nil {
		return false, fmt.Errorf("check instance admins: %w", err)
	}
	defer admins.Close()
	for admins.Next() {
		var password bool
		var provider, issuer string
		if err := admins.Scan(&password, &provider, &issuer); err != nil {
			return false, fmt.Errorf("check instance admins: %w", err)
		}
		if at := issuers[provider]; password || (at != "" && (issuer == "" || issuer == at)) {
			return true, nil
		}
	}
	return false, admins.Err()
}

// moveError explains why accounts cannot move to an address: somebody there has
// the same id already.
func moveError(err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return errManyProviders
	}
	return fmt.Errorf("move identities to the new address: %w", err)
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

// nameProvider makes the name of a new provider, which links refer to, from the
// one on its button. When accounts are connected to its address under a name that
// no saved provider has, that name is used: with another they would lose their
// way in.
func nameProvider(ctx context.Context, tx *sql.Tx, displayName, issuer string) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT oauth_provider FROM users
		WHERE oauth_issuer = ? AND oauth_provider != '' AND oauth_provider NOT IN (SELECT name FROM oauth_providers)
		GROUP BY oauth_provider ORDER BY COUNT(*) DESC, oauth_provider LIMIT 1`, NormalizeIssuer(issuer)).Scan(&name)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return name, err
	}
	base := strings.Trim(notInName.ReplaceAllString(strings.ToLower(displayName), "-"), "-")
	if len(base) > 40 {
		base = strings.TrimRight(base[:40], "-")
	}
	if base == "" {
		base = "sso"
	}
	name = base
	for n := 2; ; n++ {
		var taken bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM oauth_providers WHERE name = ?)", name).Scan(&taken); err != nil || !taken {
			return name, err
		}
		name = fmt.Sprintf("%s-%d", base, n)
	}
}

// AddOAuthProvider saves a new provider. Without a name it gets one, which r has
// afterwards, also when this fails. Accounts may still be connected under
// its name, to one that was deleted or is set in the environment. Unless that
// one had the same address, same has to say whether this is the same provider;
// nil returns ErrWhichProvider.
func AddOAuthProvider(ctx context.Context, database *sql.DB, r *OAuthProviderRow, same *bool, env EnvProvider) error {
	return changeProviders(ctx, database, env, func(tx *sql.Tx) error {
		if r.Name == "" {
			var err error
			if r.Name, err = nameProvider(ctx, tx, r.DisplayName, r.IssuerURL); err != nil {
				return fmt.Errorf("name the provider: %w", err)
			}
		}
		to := NormalizeIssuer(r.IssuerURL)
		var here, unrecorded, elsewhere int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN oauth_issuer = ?1 THEN 1 END),
			COUNT(CASE WHEN COALESCE(oauth_issuer, ?2) = ?2 THEN 1 END),
			COUNT(DISTINCT CASE WHEN oauth_issuer NOT IN (?1, ?2) THEN oauth_issuer END)
			FROM users WHERE oauth_provider = ?3`, to, unknownIssuer, r.Name).Scan(&here, &unrecorded, &elsewhere); err != nil {
			return fmt.Errorf("count connected accounts: %w", err)
		}
		if unrecorded > 0 || elsewhere > 0 {
			if same == nil {
				return ErrWhichProvider
			}
			query := "UPDATE users SET oauth_issuer = ? WHERE oauth_provider = ?"
			if *same {
				if elsewhere > 1 || (elsewhere == 1 && here > 0) {
					return errManyProviders
				}
			} else {
				query, to = query+" AND oauth_issuer IS NULL", unknownIssuer
			}
			if _, err := tx.ExecContext(ctx, query, to, r.Name); err != nil {
				return moveError(err)
			}
		}
		_, err := CreateOAuthProvider(ctx, tx, r)
		return err
	})
}

// ChangeOAuthProvider applies updates to a provider. With a new issuer address,
// same says that the provider only moved: everyone connected to it stays
// connected. Otherwise the address belongs to a different provider, whose
// identities have nothing to do with the old ones, so the old links stop
// working. nil returns ErrWhichProvider when accounts are connected.
func ChangeOAuthProvider(ctx context.Context, database *sql.DB, old *OAuthProviderRow, updates map[string]any, same *bool, env EnvProvider) error {
	return changeProviders(ctx, database, env, func(tx *sql.Tx) error {
		from := NormalizeIssuer(old.IssuerURL)
		if address, ok := updates["issuer_url"].(string); ok && NormalizeIssuer(address) != from {
			to := NormalizeIssuer(address)
			var links int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE oauth_provider = ?", old.Name).Scan(&links); err != nil {
				return fmt.Errorf("count connected accounts: %w", err)
			}
			if links > 0 && same == nil {
				return ErrWhichProvider
			}
			var err error
			if same != nil && *same {
				if _, err = tx.ExecContext(ctx, moveIssuer, to, old.Name, from); err != nil {
					err = moveError(err)
				}
			} else {
				err = setMissingIssuers(ctx, tx, old.Name, from)
			}
			if err != nil {
				return err
			}
		}
		_, err := updateOAuthProvider(ctx, tx, old.ID, updates)
		return err
	})
}

// RemoveOAuthProvider deletes a provider. The accounts connected to it keep a
// note of its address, so a later provider with its name does not get them
// unasked.
func RemoveOAuthProvider(ctx context.Context, database *sql.DB, old *OAuthProviderRow, env EnvProvider) error {
	return changeProviders(ctx, database, env, func(tx *sql.Tx) error {
		if err := setMissingIssuers(ctx, tx, old.Name, old.IssuerURL); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_providers WHERE id = ?", old.ID); err != nil {
			return fmt.Errorf("delete oauth provider: %w", err)
		}
		return nil
	})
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
