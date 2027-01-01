package db

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

// oldForm puts a database back to before connections had a table: version 23,
// or the release before, 21.
func oldForm(t *testing.T, database *sql.DB, version int, stmts ...string) {
	t.Helper()
	pending := "ALTER TABLE oauth_pending_links DROP COLUMN provider_id"
	if version == 21 {
		pending = "DROP TABLE oauth_pending_links"
	}
	for _, stmt := range append([]string{
		"DROP TABLE sso_connections", pending,
		fmt.Sprintf("DELETE FROM schema_migrations WHERE version > %d", version),
		"ALTER TABLE users ADD COLUMN oauth_provider TEXT", "ALTER TABLE users ADD COLUMN oauth_provider_id TEXT",
		"ALTER TABLE users ADD COLUMN oauth_issuer TEXT",
		"CREATE UNIQUE INDEX idx_users_oauth_provider_id ON users(oauth_provider, oauth_provider_id, COALESCE(oauth_issuer, ''))",
	}, stmts...) {
		if _, err := database.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

func TestUpgradeMovesEachConnectionToItsProvider(t *testing.T) {
	for _, version := range []int{21, 23} {
		t.Run(fmt.Sprintf("from version %d", version), func(t *testing.T) { testUpgrade(t, version) })
	}
}

func testUpgrade(t *testing.T, version int) {
	database, _ := backupFixture(t)
	oldForm(t, database, version,
		`INSERT INTO oauth_providers (id, name, display_name, provider_type, client_id, client_secret, issuer_url, enabled) VALUES
			(3, 'home', 'Home', 'generic_oidc', 'c', 's', 'https://home.example.com/', 1),
			(4, 'work', 'Work', 'authentik', 'c', 's', 'https://work.example.com/', 0)`,
		`INSERT INTO users (id, username, password_hash, token_version, oauth_provider, oauth_provider_id, oauth_issuer) VALUES
			(1, 'ana', 'hash', 5, 'home', '1', 'https://home.example.com'),
			(2, 'ben', NULL, 0, 'work', '1', 'https://work.example.com'),
			(3, 'cat', NULL, 0, 'home', '3', NULL),
			(4, 'dan', NULL, 0, 'home', '1', 'https://earlier.example.com'),
			(5, 'eve', NULL, 0, 'authentik', '1', 'https://env.example.com'),
			(6, 'fay', NULL, 0, 'authentik', '2', NULL),
			(7, 'gus', 'hash', 0, 'removed', '1', 'https://home.example.com'),
			(8, 'hal', 'hash', 0, 'home', '8', 'unknown'),
			(9, 'ida', 'hash', 0, NULL, NULL, NULL),
			(10, 'jo', 'hash', 0, 'home', '1', NULL)`)
	if version == 23 {
		if _, err := database.Exec(`INSERT INTO oauth_pending_links (browser_hash, user_id, token_version, provider, issuer, subject, expires_at)
			VALUES ('h', 9, 0, 'home', 'https://home.example.com', '9', 9999999999)`); err != nil {
			t.Fatal(err)
		}
	}
	all := func() (out []string) {
		t.Helper()
		rows, err := database.Query(`SELECT user_id || ' ' || COALESCE(provider_id, env_provider) || ' ' || issuer || ' ' || subject
			|| COALESCE(connected_at, '') || COALESCE(last_used_at, '') FROM sso_connections ORDER BY user_id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
	// jo never got in: ana has that subject, with its address.
	want := []string{
		"1 3 https://home.example.com 1", "2 4 https://work.example.com 1", "3 3 https://home.example.com 3",
		"4 3 https://earlier.example.com 1", "5 authentik https://env.example.com 1", "6 authentik  2",
	}
	for range 2 {
		if err := Migrate(t.Context(), database, "authentik"); err != nil {
			t.Fatal(err)
		}
		if got := all(); !reflect.DeepEqual(got, want) {
			t.Fatalf("connections = %q\nwant %q", got, want)
		}
	}
	if sound, err := ForeignKeysSound(t.Context(), database); !sound || err != nil {
		t.Fatalf("foreign keys are sound = %v, %v", sound, err)
	}
	if n := countRows(t, database, "SELECT COUNT(*) FROM oauth_pending_links"); n != 0 {
		t.Fatalf("%d connections still wait, for no provider", n)
	}
	var columns, tokens, others int
	if err := database.QueryRow(`SELECT (SELECT COUNT(*) FROM pragma_table_info('users') WHERE name LIKE 'oauth%'),
		(SELECT token_version FROM users WHERE id = 1), (SELECT COUNT(*) FROM users)`).Scan(&columns, &tokens, &others); err != nil || columns != 0 || tokens != 5 || others != 10 {
		t.Fatalf("%d old columns, token version %d, %d accounts, %v", columns, tokens, others, err)
	}

	env := EnvProvider{Name: "authentik", DisplayName: "Authentik", IssuerURL: "https://env.example.com/"}
	for _, c := range []struct {
		ref     ProviderRef
		subject string
		want    string
	}{
		{ProviderRef{3, "home", "https://home.example.com/"}, "1", "ana"},
		{ProviderRef{4, "work", "https://work.example.com"}, "1", "ben"},
		{ProviderRef{3, "home", "https://home.example.com"}, "3", "cat"},
		{ProviderRef{0, "authentik", env.IssuerURL}, "1", "eve"},
		{ProviderRef{0, "authentik", env.IssuerURL}, "2", "fay"},
		{ProviderRef{3, "home", "https://home.example.com"}, "8", ""},
		{ProviderRef{0, "removed", "https://home.example.com"}, "1", ""},
	} {
		u, err := GetUserByOAuthID(t.Context(), database, c.ref, c.subject)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if u != nil {
			got = u.Username
		}
		if got != c.want {
			t.Errorf("%+v %s signs in %q, want %q", c.ref, c.subject, got, c.want)
		}
	}
	// The one at an earlier address is not shown, the one in the environment is.
	for id, want := range map[int64]int{1: 1, 4: 0, 5: 1, 9: 0} {
		if got, err := SSOConnections(t.Context(), database, env, id); err != nil || len(got) != want {
			t.Errorf("account %d: %+v, %v", id, got, err)
		}
	}
}

func addTestProvider(t *testing.T, database *sql.DB, name string) *OAuthProviderRow {
	t.Helper()
	r := &OAuthProviderRow{Name: name, DisplayName: name, ProviderType: "generic_oidc", ClientID: "c", ClientSecret: "s",
		IssuerURL: "https://idp.example.com/", Scopes: "openid", Enabled: 1}
	if err := AddOAuthProvider(t.Context(), database, 0, r, nil, EnvProvider{}); err != nil {
		t.Fatal(err)
	}
	saved, err := GetOAuthProviderByName(t.Context(), database, name)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func refOf(r *OAuthProviderRow) ProviderRef { return ProviderRef{r.ID, r.Name, r.IssuerURL} }

func TestOneSubjectAtTwoProvidersIsTwoPeople(t *testing.T) {
	database, _ := backupFixture(t)
	ctx := t.Context()
	one, two := refOf(addTestProvider(t, database, "one")), refOf(addTestProvider(t, database, "two"))
	ana, _, err := CreateOAuthUser(ctx, database, "ana", nil, one, "1", "Member")
	if err != nil {
		t.Fatal(err)
	}
	ben, _, err := CreateOAuthUser(ctx, database, "ben", nil, two, "1", "Member")
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[ProviderRef]int64{one: ana, two: ben} {
		if u, err := GetUserByOAuthID(ctx, database, ref, "1"); err != nil || u == nil || u.ID != want {
			t.Fatalf("%s: %+v, %v", ref.Name, u, err)
		}
	}
	// Ana may have both, but not Ben's.
	if err := LinkOAuthToUser(ctx, database, ana, 0, two, "1", false); !errors.Is(err, ErrIdentityTaken) {
		t.Fatalf("an identity of somebody else: %v", err)
	}
	for _, subject := range []string{"2", "3"} { // the second replaces the first
		if err := LinkOAuthToUser(ctx, database, ana, 0, two, subject, false); err != nil {
			t.Fatal(err)
		}
	}
	got, err := SSOConnections(ctx, database, EnvProvider{}, ana)
	if err != nil || len(got) != 2 || got[0].Provider.Name != "one" || !got[0].LastUsedAt.Valid || !got[1].ConnectedAt.Valid || got[1].LastUsedAt.Valid {
		t.Fatalf("connections = %+v, %v", got, err)
	}
	if u, _ := GetUserByOAuthID(ctx, database, two, "2"); u != nil {
		t.Fatal("a replaced identity still signs in")
	}
	if n, err := DeleteUser(ctx, database, ben); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n := countRows(t, database, "SELECT COUNT(*) FROM sso_connections WHERE user_id = ?", ben); n != 0 {
		t.Fatalf("%d connections of a deleted account", n)
	}
}

// Foreign keys can be off (see ForeignKeysSound), and it is the same then.
func TestRemovingAProviderForgetsEveryone(t *testing.T) {
	for name, open := range map[string]func(string) (*sql.DB, error){"foreign keys off": Open, "foreign keys on": OpenEnforced} {
		t.Run(name, func(t *testing.T) {
			fixture, path := backupFixture(t)
			fixture.Close()
			database, err := open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			testRemoval(t, database)
		})
	}
}

func testRemoval(t *testing.T, database *sql.DB) {
	ctx := t.Context()
	if _, err := database.Exec(`INSERT INTO users (id, username, password_hash, instance_admin, token_version) VALUES (1, 'ana', 'hash', 1, 4), (2, 'ben', 'hash', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	gone, stays := addTestProvider(t, database, "gone"), addTestProvider(t, database, "stays")
	for id, version := range map[int64]int64{1: 4, 2: 0} {
		for _, p := range []*OAuthProviderRow{gone, stays} {
			if err := LinkOAuthToUser(ctx, database, id, version, refOf(p), fmt.Sprint(id), false); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, p := range []*OAuthProviderRow{gone, stays} {
		if err := CreateOAuthState(ctx, database, "in "+p.Name, "v", "n", nil, refOf(p)); err != nil {
			t.Fatal(err)
		}
		if err := CreateOAuthLinkState(ctx, database, "link "+p.Name, "v", "n", nil, refOf(p), 2, 0); err != nil {
			t.Fatal(err)
		}
		if err := CreatePendingLink(ctx, database, "wait "+p.Name, PendingLink{UserID: 2, Provider: refOf(p), Subject: "9"}); err != nil {
			t.Fatal(err)
		}
	}

	// It is all or nothing.
	if _, err := database.Exec(`CREATE TRIGGER stop BEFORE DELETE ON oauth_providers BEGIN SELECT RAISE(ABORT, 'stopped'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveOAuthProvider(ctx, database, 1, gone, EnvProvider{}); err == nil {
		t.Fatal("the removal did not fail")
	}
	if n := countRows(t, database, "SELECT (SELECT COUNT(*) FROM sso_connections) + (SELECT COUNT(*) FROM oauth_states) + (SELECT COUNT(*) FROM oauth_pending_links)"); n != 10 {
		t.Fatalf("a failed removal left %d of 10", n)
	}
	if _, err := database.Exec("DROP TRIGGER stop"); err != nil {
		t.Fatal(err)
	}

	if n, err := RemoveOAuthProvider(ctx, database, 1, gone, EnvProvider{}); n != 2 || err != nil {
		t.Fatalf("removed %d connections, %v", n, err)
	}
	for _, state := range []string{"in gone", "link gone"} {
		if s, err := ConsumeOAuthState(ctx, database, state); s != nil || err != nil {
			t.Fatalf("%s is left: %v", state, err)
		}
	}
	if _, _, err := GetPendingLink(ctx, database, "wait gone"); !errors.Is(err, ErrPendingLinkGone) {
		t.Fatalf("an identity of it still waits for a password: %v", err)
	}
	if l, _, err := GetPendingLink(ctx, database, "wait stays"); err != nil || l.Provider.ID != stays.ID {
		t.Fatalf("the one of the other provider: %+v, %v", l, err)
	}
	// Someone on the way back from it gets no connection, and no account.
	if err := LinkOAuthToUser(ctx, database, 2, 0, refOf(gone), "2", false); !errors.Is(err, ErrProviderGone) {
		t.Fatalf("connected to a removed provider: %v", err)
	}
	if _, _, err := CreateOAuthUser(ctx, database, "cat", nil, refOf(gone), "3", "Member"); !errors.Is(err, ErrProviderGone) {
		t.Fatalf("an account from a removed provider: %v", err)
	}
	again := addTestProvider(t, database, "gone")
	if again.ID == gone.ID {
		t.Fatal("the row number is used again")
	}
	if u, err := GetUserByOAuthID(ctx, database, refOf(again), "1"); u != nil || err != nil {
		t.Fatalf("adding it again connected %+v, %v", u, err)
	}
	if n := countRows(t, database, "SELECT COUNT(*) FROM sso_connections WHERE provider_id = ?", stays.ID); n != 2 {
		t.Fatalf("%d connections to the other provider", n)
	}
	if n := countRows(t, database, "SELECT COUNT(*) FROM users WHERE password_hash = 'hash' AND token_version = CASE id WHEN 1 THEN 4 ELSE 0 END"); n != 2 {
		t.Fatal("the removal changed an account")
	}
	if s, err := ConsumeOAuthState(ctx, database, "in stays"); s == nil || err != nil {
		t.Fatalf("a sign-in with the other provider ended: %v", err)
	}

	// Turned off or moved is as good as gone for who is on the way back.
	if err := ChangeOAuthProvider(ctx, database, 1, again, map[string]any{"enabled": 0}, nil, EnvProvider{}); err != nil {
		t.Fatal(err)
	}
	if err := LinkOAuthToUser(ctx, database, 2, 0, refOf(again), "2", false); !errors.Is(err, ErrProviderGone) {
		t.Fatalf("connected to a provider that is off: %v", err)
	}
	moved := refOf(stays)
	moved.Issuer = "https://new.example.com"
	if err := LinkOAuthToUser(ctx, database, 2, 0, moved, "9", false); !errors.Is(err, ErrProviderGone) {
		t.Fatalf("connected at another address: %v", err)
	}
}

func TestWhoIsLeftWithoutAWayIn(t *testing.T) {
	database, _ := backupFixture(t)
	ctx := t.Context()
	one, two := addTestProvider(t, database, "one"), addTestProvider(t, database, "two")
	if _, err := database.Exec(`INSERT INTO users (id, username, password_hash, instance_admin, disabled) VALUES
		(1, 'admin', 'hash', 1, 0), (2, 'password', 'hash', 0, 0), (3, 'only one', NULL, 0, 0), (4, 'both', NULL, 0, 0), (5, 'disabled', NULL, 0, 1)`); err != nil {
		t.Fatal(err)
	}
	for id := 1; id <= 5; id++ {
		if _, err := database.Exec("INSERT INTO sso_connections (user_id, provider_id, issuer, subject) VALUES (?, ?, 'https://idp.example.com', ?)", id, one.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Exec("INSERT INTO sso_connections (user_id, provider_id, issuer, subject) VALUES (4, ?, 'https://idp.example.com', '4')", two.ID); err != nil {
		t.Fatal(err)
	}
	env := EnvProvider{Name: "authentik", DisplayName: "Authentik", IssuerURL: "https://env.example.com"}
	check := func(why string, env EnvProvider, allow bool, want ProviderPeople) {
		t.Helper()
		got, err := PeopleOfProviders(ctx, database, env, allow)
		if err != nil || got[one.ID] != want {
			t.Errorf("%s: %+v, %v, want %+v", why, got[one.ID], err, want)
		}
	}
	check("passwords on", EnvProvider{}, true, ProviderPeople{5, 1, true})
	check("passwords off", EnvProvider{}, false, ProviderPeople{5, 2, false})
	if _, err := database.Exec("UPDATE oauth_providers SET enabled = 0 WHERE id = ?", two.ID); err != nil {
		t.Fatal(err)
	}
	// The last provider: without one, passwords work whatever the setting says.
	check("no provider left", EnvProvider{}, false, ProviderPeople{5, 2, true})
	check("the one in the environment left", env, false, ProviderPeople{5, 3, false})
	if _, err := database.Exec("INSERT INTO sso_connections (user_id, env_provider, issuer, subject) VALUES (3, 'authentik', '', '3')"); err != nil {
		t.Fatal(err)
	}
	check("connected to the one in the environment", env, true, ProviderPeople{5, 1, true})
}
