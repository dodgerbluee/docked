package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
)

// fakeProvider knows one client and remembers the secrets it was sent.
func fakeProvider(t *testing.T) (address string, secrets *[]string, last *url.Values) {
	t.Helper()
	secrets, last = &[]string{}, &url.Values{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		if r.URL.Path != "/token" {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token"})
			return
		}
		_ = r.ParseForm()
		*last = r.PostForm
		*secrets = append(*secrets, r.PostForm.Get("client_secret"))
		answer := "invalid_client"
		if r.PostForm.Get("client_id") == "c" && r.PostForm.Get("client_secret") == "saved" {
			answer = "invalid_grant"
		}
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": answer})
	}))
	t.Cleanup(srv.Close)
	return srv.URL, secrets, last
}

func TestTestingAProvider(t *testing.T) {
	env := newTestEnv(t, true)
	env.addProvider(t)
	saved, secrets, last := fakeProvider(t)
	other, otherSecrets, _ := fakeProvider(t)
	if _, err := env.database.Exec("UPDATE oauth_providers SET issuer_url = ?, client_secret = 'saved' WHERE id = 7", saved); err != nil {
		t.Fatal(err)
	}
	admin := env.token(t, env.adminID, "admin")
	q := `mutation($in: TestSSOProviderInput!) { testSSOProvider(input: $in) { works reason } }`
	test := func(in map[string]any, want, reason string) {
		t.Helper()
		r := mustGQL(t, env.gql(t, admin, q, map[string]any{"in": in}))
		got := string(r.Data["testSSOProvider"])
		if !strings.HasPrefix(got, `{"works":`+want+`,`) || !strings.Contains(got, reason) {
			t.Fatalf("%v: %s, want %s %q", in, got, want, reason)
		}
	}
	wantGQLError(t, env.gql(t, env.token(t, env.memberID, "member"), q, map[string]any{"in": map[string]any{"id": "7"}}), "instance administrator required")
	wantGQLError(t, env.gql(t, admin, q, map[string]any{"in": map[string]any{"id": "99"}}), "provider not found")
	if len(*secrets) != 0 {
		t.Fatal("a refused test reached the provider")
	}

	// The row sends the id alone, the form all its fields.
	test(map[string]any{"id": "7"}, "true", `"reason":null`)
	if got := last.Get("redirect_uri"); got != env.ts.URL+"/api/auth/oauth/callback" {
		t.Fatalf("redirect_uri = %q", got)
	}
	test(map[string]any{"id": "7", "issuerUrl": saved, "clientId": "c", "clientSecret": ""}, "true", "")
	test(map[string]any{"id": "7", "issuerUrl": saved, "clientId": "c", "clientSecret": "new"}, "false", "does not accept")
	test(map[string]any{"issuerUrl": saved, "clientId": "c", "clientSecret": "saved"}, "true", "")

	// The saved secret stays with its address and client.
	*secrets = nil
	test(map[string]any{"id": "7", "issuerUrl": other, "clientId": "c"}, "null", "Enter the client ID and secret")
	test(map[string]any{"id": "7", "issuerUrl": other}, "null", "Enter the client ID and secret")
	test(map[string]any{"id": "7", "issuerUrl": saved, "clientId": "other"}, "null", "Enter the client ID and secret")
	test(map[string]any{"issuerUrl": saved, "clientId": "c"}, "null", "Enter the client ID and secret")
	if len(*secrets)+len(*otherSecrets) != 0 {
		t.Fatalf("secrets sent: %q, %q", *secrets, *otherSecrets)
	}
	test(map[string]any{"id": "7", "issuerUrl": other, "clientId": "c", "clientSecret": "typed"}, "false", "does not accept")
	if _, err := env.database.Exec("UPDATE oauth_providers SET client_secret = 'enc:v1:broken' WHERE id = 7"); err != nil {
		t.Fatal(err)
	}
	test(map[string]any{"id": "7"}, "false", "can’t be read any more")
	r := mustGQL(t, env.gql(t, admin, `{ ssoProviders { hasClientSecret } }`, nil))
	if got := string(r.Data["ssoProviders"]); got != `[{"hasClientSecret":false}]` {
		t.Fatalf("an unreadable secret: %s", got)
	}
	if len(*otherSecrets) != 1 || (*otherSecrets)[0] != "typed" {
		t.Fatalf("sent to the new address: %q", *otherSecrets)
	}
}

func TestAnAdminDisconnectsSingleSignOn(t *testing.T) {
	env := newTestEnv(t, true)
	admin, member := env.token(t, env.adminID, "admin"), env.token(t, env.memberID, "member")
	disconnect := func(token string, id int64) gqlResp {
		return env.gql(t, token, fmt.Sprintf(`mutation { disconnectUserSSO(userId: %d) { success } }`, id), nil)
	}
	links := func() (n int) {
		if err := env.database.QueryRow("SELECT COUNT(*) FROM sso_connections").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	wantGQLError(t, disconnect(admin, env.memberID), "not connected")
	env.connectEveryone(t)
	sso := db.ProviderRef{ID: 7, Name: "sso", Issuer: "https://one.example.com"}
	if err := db.CreateOAuthLinkState(t.Context(), env.database, "state", "v", "n", nil, sso, env.memberID, 0); err != nil {
		t.Fatal(err)
	}

	if err := db.CreatePendingLink(t.Context(), env.database, "browser", db.PendingLink{UserID: env.memberID,
		Provider: db.ProviderRef{ID: 1, Name: "sso", Issuer: "https://two.example.com"}, Subject: "p"}); err != nil {
		t.Fatal(err)
	}

	code, _, err := db.CreateEnrollmentToken(t.Context(), env.database, env.memberID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RememberAddress(t.Context(), env.database, env.memberID, "x"); err != nil {
		t.Fatal(err)
	}

	wantGQLError(t, disconnect("", env.memberID), "authentication required")
	wantGQLError(t, disconnect(member, env.memberID), "instance administrator required")
	wantGQLError(t, disconnect(member, env.adminID), "instance administrator required")
	wantGQLError(t, disconnect(admin, env.adminID), "Settings > Account")
	wantGQLError(t, disconnect(admin, 999), "user not found")
	var hash string
	if err := env.database.QueryRow("SELECT password_hash FROM users WHERE id = ?", env.memberID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	setHash := func(v any) {
		if _, err := env.database.Exec("UPDATE users SET password_hash = ? WHERE id = ?", v, env.memberID); err != nil {
			t.Fatal(err)
		}
	}
	setHash(nil)
	wantGQLError(t, disconnect(admin, env.memberID), "Set a password first")
	if done, err := db.UnlinkOAuthByAdmin(t.Context(), env.database, sso, env.memberID); done || err != nil {
		t.Fatalf("without a password: %v, %v", done, err)
	}
	setHash(hash)
	if n := links(); n != 2 {
		t.Fatalf("a refusal removed a link: %d left", n)
	}
	mustGQL(t, env.gql(t, member, `{ me { id } }`, nil))

	mustGQL(t, disconnect(admin, env.memberID))
	if n := links(); n != 1 {
		t.Fatalf("%d connections left, want that of the admin", n)
	}
	if r := env.gql(t, member, `{ users { id } }`, nil); len(r.Errors) == 0 {
		t.Fatal("the old session still works")
	}
	if state, err := db.ConsumeOAuthState(t.Context(), env.database, "state"); state != nil || err != nil {
		t.Fatalf("the pending connection is still there: %+v, %v", state, err)
	}
	var waiting int
	if err := env.database.QueryRow("SELECT COUNT(*) FROM oauth_pending_links").Scan(&waiting); err != nil || waiting != 0 {
		t.Fatalf("%d identities still wait for a password, %v", waiting, err)
	}
	var addresses int
	if err := env.database.QueryRow("SELECT COUNT(*) FROM known_addresses WHERE user_id = ?", env.memberID).Scan(&addresses); err != nil || addresses != 0 {
		t.Fatalf("%d known addresses left, %v", addresses, err)
	}
	if _, ok := db.ConsumeEnrollmentToken(t.Context(), env.database, code); !ok {
		t.Fatal("the runner code stopped working")
	}
	mustGQL(t, env.gql(t, admin, `{ me { id } }`, nil))
	mustGQL(t, env.gqlAs(t, "10.20.0.9", "", `mutation { login(input: {username: "member", password: "memberpass"}) { token } }`, nil))
}

// connectEveryone gives every account an identity at provider 7, which is off,
// and returns how to count them.
func (env *testEnv) connectEveryone(t *testing.T) (connected func() int) {
	t.Helper()
	if _, err := env.database.Exec(`INSERT OR IGNORE INTO oauth_providers (id, name, display_name, provider_type, client_id, client_secret, issuer_url, enabled)
		VALUES (7, 'sso', 'SSO', 'generic_oidc', 'c', 's', 'https://one.example.com', 0);
		INSERT OR IGNORE INTO sso_connections (user_id, provider_id, issuer, subject) SELECT id, 7, 'https://one.example.com', 'p' || id FROM users`); err != nil {
		t.Fatal(err)
	}
	return func() (n int) {
		if err := env.database.QueryRow("SELECT COUNT(*) FROM sso_connections").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
}

const disconnectOwn = `mutation($p: String!) { disconnectSSO(currentPassword: $p) { success } }`

func TestDisconnectingYourselfTakesThePassword(t *testing.T) {
	env := newTestEnv(t, true)
	connected := env.connectEveryone(t)
	member := env.token(t, env.memberID, "member")
	if r := env.gql(t, member, `mutation { disconnectSSO { success } }`, nil); len(r.Errors) == 0 {
		t.Fatal("done without a password")
	}
	wantGQLError(t, env.gql(t, member, disconnectOwn, map[string]any{"p": ""}), "Enter your current password")
	wantGQLError(t, env.gql(t, member, disconnectOwn, map[string]any{"p": "adminpass"}), "current password is incorrect")
	if n := connected(); n != 2 {
		t.Fatalf("a refusal disconnected: %d left", n)
	}
	mustGQL(t, env.gql(t, member, disconnectOwn, map[string]any{"p": "memberpass"}))
	if n := connected(); n != 1 {
		t.Fatalf("%d connected, want 1", n)
	}
	mustGQL(t, env.gql(t, member, `{ me { id } }`, nil))
}

// With password sign-in off, a password lets only instance admins in.
func TestNobodyIsDisconnectedFromTheOnlyWayIn(t *testing.T) {
	env := newTestEnvCfg(t, true, config.OAuthConfig{
		Enabled: true, Provider: "authentik", IssuerURL: "https://idp.example.com",
		ClientID: "cid", ClientSecret: "sec", AllowLocalLogin: false,
	})
	connected := env.connectEveryone(t)
	admin, member := env.token(t, env.adminID, "admin"), env.token(t, env.memberID, "member")
	other := func(id int64) string {
		return fmt.Sprintf(`mutation { disconnectUserSSO(userId: %d) { success } }`, id)
	}
	const off = "Signing in with a password is turned off"
	wantGQLError(t, env.gql(t, admin, other(env.memberID), nil), off)
	wantGQLError(t, env.gql(t, member, disconnectOwn, map[string]any{"p": "memberpass"}), off)
	if n := connected(); n != 2 {
		t.Fatalf("a refusal disconnected: %d left", n)
	}
	mustGQL(t, env.gql(t, member, `{ me { id } }`, nil))

	// Instance admins can still use theirs, as at sign-in.
	second, err := db.CreateUser(t.Context(), env.database, "second", "hash", "Administrator", 1)
	if err != nil {
		t.Fatal(err)
	}
	env.connectEveryone(t)
	mustGQL(t, env.gql(t, admin, other(second), nil))
	mustGQL(t, env.gql(t, admin, disconnectOwn, map[string]any{"p": "adminpass"}))
	if n := connected(); n != 1 {
		t.Fatalf("%d connected, want 1", n)
	}

	if err := db.SetSystemSetting(t.Context(), env.database, "oauth_allow_local_login", "true"); err != nil {
		t.Fatal(err)
	}
	mustGQL(t, env.gql(t, admin, other(env.memberID), nil))
	if n := connected(); n != 0 {
		t.Fatalf("%d connected, want 0", n)
	}
}

func TestANewProviderIsNamedAfterItsButton(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	create := func(button, issuer string, more map[string]any) gqlResp {
		in := map[string]any{"displayName": button, "clientId": "c", "clientSecret": "s", "issuerUrl": issuer, "currentPassword": "adminpass"}
		for k, v := range more {
			in[k] = v
		}
		return env.gql(t, admin, `mutation($in: CreateSSOProviderInput!) { createSSOProvider(input: $in) { success } }`, map[string]any{"in": in})
	}
	last := func(want string) {
		t.Helper()
		var got string
		if err := env.database.QueryRow("SELECT name || ' ' || provider_type || ' ' || auto_register || enabled FROM oauth_providers ORDER BY id DESC LIMIT 1").Scan(&got); err != nil || got != want {
			t.Fatalf("saved %q, %v, want %q", got, err, want)
		}
	}
	const at = "https://one.example.com"
	for _, c := range []struct{ button, name string }{
		{"Home login", "home-login"}, {"  HOME -- login!", "home-login-2"}, {"Home-Login", "home-login-3"},
		{"家", "sso"}, {"!", "sso-2"}, {"X", "x"}, {strings.Repeat("a", 60), strings.Repeat("a", 40)},
	} {
		mustGQL(t, create(c.button, at, nil))
		last(c.name + " generic_oidc 01")
	}
	mustGQL(t, create("Named", at, map[string]any{"name": "own_name", "providerType": "authentik", "autoRegister": true}))
	last("own_name authentik 11")
	wantGQLError(t, create("   ", at, nil), "missing required fields")
	wantGQLError(t, create("Named", at, map[string]any{"name": "own_name"}), "already exists")
	wantGQLError(t, create(" named ", at, nil), "Another provider has that name on its button")
	wantGQLError(t, env.gql(t, admin, `mutation { updateSSOProvider(id: 1, input: {displayName: "Named"}) { success } }`, nil), "Another provider has that name on its button")
	mustGQL(t, env.gql(t, admin, `mutation { updateSSOProvider(id: 1, input: {displayName: "HOME LOGIN"}) { success } }`, nil))
}

func TestANewProviderKeepsEarlierAccountsInReach(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	link := func(name, issuer string) {
		t.Helper()
		if _, err := env.database.Exec("DELETE FROM oauth_providers"); err != nil {
			t.Fatal(err)
		}
		if _, err := env.database.Exec("DELETE FROM sso_connections"); err != nil {
			t.Fatal(err)
		}
		if _, err := env.database.Exec("INSERT INTO sso_connections (user_id, env_provider, issuer, subject) VALUES (?, ?, ?, '1')", env.memberID, name, issuer); err != nil {
			t.Fatal(err)
		}
	}
	button := "Home login"
	create := func(more string) gqlResp {
		return env.gql(t, admin, `mutation { createSSOProvider(input: {displayName: "`+button+`", clientId: "c", clientSecret: "s", issuerUrl: "https://one.example.com/", currentPassword: "adminpass"`+more+`}) { success } }`, nil)
	}
	reached := func(name string) bool {
		t.Helper()
		saved, err := db.GetOAuthProviderByName(t.Context(), env.database, name)
		if err != nil || saved == nil {
			t.Fatalf("no provider %s: %v", name, err)
		}
		u, err := db.GetUserByOAuthID(t.Context(), env.database, db.ProviderRef{ID: saved.ID, Issuer: "https://one.example.com"}, "1")
		if err != nil {
			t.Fatal(err)
		}
		return u != nil
	}

	// Its name belongs to accounts of another address: the question, with the name.
	link("home-login", "https://old.example.com")
	r := create("")
	wantGQLError(t, r, "same provider")
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "SAME_PROVIDER" || r.Errors[0].Extensions["name"] != "home-login" {
		t.Fatalf("errors = %+v", r.Errors)
	}
	mustGQL(t, create(`, name: "home-login", sameProvider: true`))
	if !reached("home-login") {
		t.Fatal("the moved provider lost its account")
	}
	link("home-login", "https://old.example.com")
	mustGQL(t, create(`, sameProvider: false`))
	if reached("home-login") {
		t.Fatal("a different provider got the account")
	}

	// The next free name is asked about too.
	link("home-login-2", "https://old.example.com")
	mustGQL(t, create(""))
	button = "Home-login"
	wantGQLError(t, create(""), "same provider")

	// At the same address the accounts stay connected, whatever the button says.
	link("authentik", "https://one.example.com")
	mustGQL(t, create(""))
	if !reached("authentik") {
		t.Fatal("the same provider with another name on its button lost its account")
	}
}

func TestANewPasswordOrDisablingEndsRunnerCodes(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	for _, change := range []string{`password: "another-password"`, `disabled: true`} {
		code, _, err := db.CreateEnrollmentToken(t.Context(), env.database, env.memberID)
		if err != nil {
			t.Fatal(err)
		}
		mustGQL(t, env.gql(t, admin, `mutation($id: ID!) { updateUser(id: $id, input: {`+change+`, currentPassword: "adminpass"}) { id } }`, map[string]any{"id": env.memberID}))
		if _, ok := db.ConsumeEnrollmentToken(t.Context(), env.database, code); ok {
			t.Fatalf("a runner code still works after %s", change)
		}
	}
}

func TestEachConnectionIsItsOwn(t *testing.T) {
	env := newTestEnvCfg(t, true, config.OAuthConfig{Enabled: true, Provider: "authentik", IssuerURL: "https://env.example.com",
		ClientID: "cid", ClientSecret: "sec", AllowLocalLogin: true})
	env.connectEveryone(t) // provider 7, which is off
	if _, err := env.database.Exec(`
		INSERT INTO oauth_providers (id, name, display_name, provider_type, client_id, client_secret, issuer_url) VALUES (8, 'home', 'Home login', 'generic_oidc', 'c', 's', 'https://one.example.com');
		INSERT INTO sso_connections (user_id, provider_id, issuer, subject, connected_at) SELECT id, 8, 'https://one.example.com', 'p' || id, '2026-05-01 10:00:00' FROM users;
		INSERT INTO sso_connections (user_id, env_provider, issuer, subject) SELECT id, 'authentik', '', id FROM users`); err != nil {
		t.Fatal(err)
	}
	admin, member := env.token(t, env.adminID, "admin"), env.token(t, env.memberID, "member")
	mine := func(token string) string {
		t.Helper()
		return string(mustGQL(t, env.gql(t, token, `{ me { ssoProvider ssoConnections { provider displayName enabled connectedAt lastUsedAt } } }`, nil)).Data["me"])
	}
	const envOne = `{"provider":"authentik","displayName":"Authentik","enabled":true,"connectedAt":null,"lastUsedAt":null}`
	const off = `{"provider":"sso","displayName":"SSO","enabled":false,"connectedAt":null,"lastUsedAt":null}`
	const home = `{"provider":"home","displayName":"Home login","enabled":true,"connectedAt":"2026-05-01T10:00:00Z","lastUsedAt":null}`
	if got, want := strings.ReplaceAll(mine(member), ".000Z", "Z"), `{"ssoProvider":"authentik","ssoConnections":[`+envOne+`,`+off+`,`+home+`]}`; got != want {
		t.Fatalf("me = %s\nwant %s", got, want)
	}

	own := `mutation($p: String) { disconnectSSO(currentPassword: "memberpass", provider: $p) { success } }`
	wantGQLError(t, env.gql(t, member, own, nil), "Say which one")
	wantGQLError(t, env.gql(t, member, own, map[string]any{"p": "other"}), "not connected to that provider")
	mustGQL(t, env.gql(t, member, own, map[string]any{"p": "home"}))
	wantGQLError(t, env.gql(t, member, own, map[string]any{"p": "home"}), "not connected to that provider")
	if got := mine(member); !strings.Contains(got, envOne+","+off+"]") {
		t.Fatalf("after one: %s", got)
	}

	other := `mutation($p: String) { disconnectUserSSO(userId: "` + fmt.Sprint(env.memberID) + `", provider: $p) { success } }`
	wantGQLError(t, env.gql(t, admin, other, nil), "Say which one")
	mustGQL(t, env.gql(t, admin, other, map[string]any{"p": "authentik"}))
	member = env.gqlToken(t, env.memberID)
	if got := mine(member); !strings.Contains(got, `"ssoConnections":[`+off+`]`) {
		t.Fatalf("after two: %s", got)
	}

	ask := `{ ssoProviders { name connectedCount strandedCount passwordsWorkWithoutIt } }`
	got := string(mustGQL(t, env.gql(t, admin, ask, nil)).Data["ssoProviders"])
	if want := `[{"name":"sso","connectedCount":2,"strandedCount":0,"passwordsWorkWithoutIt":true},{"name":"home","connectedCount":1,"strandedCount":0,"passwordsWorkWithoutIt":true}]`; got != want {
		t.Fatalf("providers = %s", got)
	}
	mustGQL(t, env.gql(t, admin, `mutation { deleteSSOProvider(id: 7) { success } }`, nil))
	if got := mine(member); got != `{"ssoProvider":null,"ssoConnections":[]}` {
		t.Fatalf("after the removal: %s", got)
	}
	if got := mine(admin); !strings.Contains(got, envOne) || !strings.Contains(got, `"provider":"home"`) || strings.Contains(got, `"provider":"sso"`) {
		t.Fatalf("the admin after the removal: %s", got)
	}
}

// gqlToken is a new session of an account whose sessions ended.
func (env *testEnv) gqlToken(t *testing.T, id int64) string {
	t.Helper()
	u, err := db.GetUserByID(t.Context(), env.database, id)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := auth.GenerateTokens(u.ID, u.Username, u.Role, u.TokenVersion)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// A provider saved with the address of the one in the environment stands beside
// it, or takes its place when the client is the same too.
func TestASavedProviderBesideTheOneInTheEnvironment(t *testing.T) {
	env := newTestEnvCfg(t, true, config.OAuthConfig{Enabled: true, Provider: "authentik", IssuerURL: "https://env.example.com",
		ClientID: "cid", ClientSecret: "sec", AllowLocalLogin: true})
	if _, err := env.database.Exec("INSERT INTO sso_connections (user_id, env_provider, issuer, subject) VALUES (?, 'authentik', 'https://env.example.com', '1')", env.memberID); err != nil {
		t.Fatal(err)
	}
	admin := env.token(t, env.adminID, "admin")
	create := func(button, client string) gqlResp {
		return env.gql(t, admin, `mutation($b: String!, $c: String!) { createSSOProvider(input: {displayName: $b, clientId: $c, clientSecret: "s", issuerUrl: "https://env.example.com/", currentPassword: "adminpass"}) { success } }`,
			map[string]any{"b": button, "c": client})
	}
	providers := func() (got string) {
		t.Helper()
		if err := env.database.QueryRow(`SELECT COALESCE((SELECT group_concat(name) FROM oauth_providers), '') || ' ' || COALESCE(env_provider, 'row ' || provider_id) FROM sso_connections`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	wantGQLError(t, create("authentik", "another"), "Another provider has that name")
	mustGQL(t, create("Second", "another"))
	if got := providers(); got != "second authentik" {
		t.Fatalf("another client: %s", got)
	}
	mustGQL(t, create("Authentik", "cid"))
	if got := providers(); got != "second,authentik row 2" && got != "authentik,second row 2" {
		t.Fatalf("the same client: %s", got)
	}
}
