package handlers

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
)

// signsIn makes a provider answer about one person.
func (f *fakeIdP) signsIn(sub, username string) {
	f.idTokenOverride = func(nonce string) *string {
		raw := f.signIDToken(jwt.MapClaims{"sub": sub, "nonce": nonce, "preferred_username": username})
		return &raw
	}
}

func TestSeveralProvidersSignInDifferentPeople(t *testing.T) {
	database := newOAuthTestDB(t)
	home, work := newFakeIdP(t), newFakeIdP(t)
	env := newFakeIdP(t)
	insertOAuthProvider(t, database, "work", work.srv.URL, 1) // added first
	insertOAuthProvider(t, database, "home", home.srv.URL, 1)
	h := newOAuthRouter(database, config.OAuthConfig{Enabled: true, Provider: "generic_oidc", AutoRegister: true, DefaultRole: "Member",
		IssuerURL: env.srv.URL, ClientID: oauthTestClientID, ClientSecret: oauthTestClientSecret, AllowLocalLogin: true})
	auth.SetSecret(authTestSecret)
	auth.ResetLimits()
	t.Cleanup(auth.ResetLimits)

	_, body := doJSON(t, h, http.MethodGet, "/auth/oauth/providers", nil, "")
	var order []string
	for _, p := range body["providers"].([]any) {
		order = append(order, p.(map[string]any)["name"].(string))
	}
	if got := strings.Join(order, " "); got != "generic_oidc work home" {
		t.Fatalf("buttons = %s", got)
	}

	idps := map[string]*fakeIdP{"home": home, "work": work, "generic_oidc": env}
	// signIn starts with one provider and returns what the callback leads to.
	// waiting is the cookie of a connection that waits for a password.
	waiting := ""
	signIn := func(name string) url.Values {
		t.Helper()
		state, nonce, _, cookie := startFlow(t, h, database, name)
		idps[name].nonce = nonce
		resp := doOAuthGet(t, h, "/auth/oauth/callback?code=c&state="+state, map[string]string{"Cookie": cookie})
		waiting = ""
		for _, c := range resp.Cookies() {
			if c.Name == oauthLinkCookieName {
				waiting = c.Name + "=" + c.Value
			}
		}
		loc, _ := url.Parse(resp.Header.Get("Location"))
		return loc.Query()
	}
	for name, idp := range idps {
		idp.signsIn("1", "from-"+name)
		if q := signIn(name); len(q) != 0 || waiting != "" {
			t.Fatalf("%s: %v", name, q)
		}
	}
	var people, used int
	if err := database.QueryRow("SELECT COUNT(DISTINCT user_id), COUNT(last_used_at) FROM sso_connections WHERE subject = '1'").Scan(&people, &used); err != nil || people != 3 || used != 3 {
		t.Fatalf("one subject at three providers is %d people, %d used, %v", people, used, err)
	}

	// The answer of one never finishes what was started with another: neither its
	// token, nor its state once another provider has the name.
	state, nonce, _, cookie := startFlow(t, h, database, "home")
	work.nonce = nonce
	home.idTokenOverride = func(nonce string) *string { return work.idTokenOverride(nonce) }
	resp := doOAuthGet(t, h, "/auth/oauth/callback?code=c&state="+state, map[string]string{"Cookie": cookie})
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "error=Sign-in+verification+failed") {
		t.Fatalf("a token of another provider ended at %s", loc)
	}
	home.signsIn("1", "from-home")
	state, nonce, _, cookie = startFlow(t, h, database, "home")
	home.nonce = nonce
	if _, err := database.Exec("UPDATE oauth_states SET provider_id = 1 WHERE state = ?", state); err != nil {
		t.Fatal(err)
	}
	resp = doOAuthGet(t, h, "/auth/oauth/callback?code=c&state="+state, map[string]string{"Cookie": cookie})
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "changed+or+removed") {
		t.Fatalf("a state of another row ended at %s", loc)
	}

	// An account that has a provider can get another with its password.
	hash, err := auth.HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("UPDATE users SET password_hash = ? WHERE username = 'from-work'", hash); err != nil {
		t.Fatal(err)
	}
	home.signsIn("2", "from-work")
	if q := signIn("home"); waiting == "" {
		t.Fatalf("an account with another provider: %v", q)
	}
	if status, body := link(t, h, http.MethodPost, waiting, "password123"); status != http.StatusOK {
		t.Fatalf("connect: %d %v", status, body)
	}
	if q := signIn("home"); len(q) != 0 || waiting != "" {
		t.Fatalf("after connecting: %v", q)
	}
	work.signsIn("1", "from-work")
	if q := signIn("work"); len(q) != 0 || waiting != "" {
		t.Fatalf("the provider it had: %v", q)
	}

	// Somebody else there with the same username gets told, not the account.
	home.signsIn("3", "from-work")
	if q := signIn("home"); !strings.Contains(q.Get("error"), "is connected to another account at SSO Test") {
		t.Fatalf("somebody else: %v", q)
	}
	if _, err := database.Exec("UPDATE users SET disabled = 1 WHERE username = 'from-work'"); err != nil {
		t.Fatal(err)
	}
	env.signsIn("4", "from-work")
	if q := signIn("generic_oidc"); q.Get("error") != errAccountDisabled.Error() {
		t.Fatalf("a disabled account: %v", q)
	}
	if _, err := database.Exec("UPDATE users SET disabled = 0 WHERE username = 'from-work'"); err != nil {
		t.Fatal(err)
	}

	// A question that is open when the provider goes cannot be answered.
	if q := signIn("generic_oidc"); waiting == "" {
		t.Fatalf("the provider of the environment: %v", q)
	}
	same := false
	if err := db.AddOAuthProvider(t.Context(), database, 0, &db.OAuthProviderRow{Name: "generic_oidc", DisplayName: "Saved", ProviderType: "generic_oidc",
		ClientID: oauthTestClientID, ClientSecret: "s", IssuerURL: "https://other.example.com", Enabled: 1}, &same, db.EnvProvider{Name: "generic_oidc"}); err != nil {
		t.Fatal(err)
	}
	if status, body := link(t, h, http.MethodPost, waiting, "password123"); status != http.StatusBadRequest || body["error"] != db.ErrPendingLinkGone.Error() {
		t.Fatalf("connect after the provider went: %d %v", status, body)
	}
}

// Turning a provider off ends new connections on the server at once, also where
// the list of providers was read before that.
func TestAProviderThatIsOffConnectsNobody(t *testing.T) {
	const off = "UPDATE oauth_providers SET enabled = 0"
	connected := func(database *sql.DB) (n int) {
		if err := database.QueryRow("SELECT COUNT(*) FROM sso_connections").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	session := func(database *sql.DB) string {
		token, _, err := auth.GenerateTokens(1, "localuser", "Member", 0)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	t.Run("start", func(t *testing.T) {
		_, database, _, _ := linkSetup(t)
		mustExecSQL(t, database, off)
		h := newOAuthRouter(database, config.OAuthConfig{})
		status, body := doJSON(t, h, http.MethodPost, "/auth/oauth/connect", map[string]any{"provider": "myidp", "currentPassword": "Str0ngPass!"}, session(database))
		if status != http.StatusBadRequest || body["error"] != "That sign-in provider is not set up" {
			t.Fatalf("connect = %d %v", status, body)
		}
	})
	for _, reload := range []bool{false, true} {
		t.Run(fmt.Sprintf("way back, providers read again %v", reload), func(t *testing.T) {
			h, database, idp, _ := linkSetup(t)
			token := session(database)
			status, body := doJSON(t, h, http.MethodPost, "/auth/oauth/connect", map[string]any{"provider": "myidp", "currentPassword": "Str0ngPass!"}, token)
			if status != http.StatusOK {
				t.Fatalf("connect = %d %v", status, body)
			}
			address, _ := url.Parse(body["url"].(string))
			idp.nonce = address.Query().Get("nonce")
			state := address.Query().Get("state")
			mustExecSQL(t, database, off)
			if reload {
				h = newOAuthRouter(database, config.OAuthConfig{})
			}
			resp := doOAuthGet(t, h, "/auth/oauth/callback?code=c&state="+state,
				map[string]string{"Cookie": oauthStateCookieName + "=" + state + "; docked_session_1=" + token})
			if loc := resp.Header.Get("Location"); !(strings.Contains(loc, "changed+or+removed") || strings.Contains(loc, "not+available")) || connected(database) != 0 {
				t.Fatalf("ended at %s with %d connections", loc, connected(database))
			}
		})
		t.Run(fmt.Sprintf("password, providers read again %v", reload), func(t *testing.T) {
			h, database, _, browser := linkSetup(t)
			cookie := browser()
			mustExecSQL(t, database, off)
			if reload {
				h = newOAuthRouter(database, config.OAuthConfig{})
			}
			if status, body := link(t, h, http.MethodPost, cookie, "Str0ngPass!"); status != http.StatusBadRequest || connected(database) != 0 {
				t.Fatalf("connect = %d %v with %d connections", status, body, connected(database))
			}
		})
	}
}

// An answer that names its sender has to come from the provider that was asked.
// Otherwise the code goes nowhere.
func TestAnAnswerFromAnotherIssuerIsRefused(t *testing.T) {
	database := newOAuthTestDB(t)
	idp := newFakeIdP(t)
	// The address as typed is not the issuer that the provider gives.
	typed := idp.srv.URL + "/"
	insertOAuthProvider(t, database, "myidp", typed, 1)
	h := newOAuthRouter(database, config.OAuthConfig{})
	auth.SetSecret(authTestSecret)
	for _, c := range []struct {
		name, query string
		ok          bool
	}{
		{"another", "&iss=" + url.QueryEscape("https://other.example.com"), false},
		{"as typed", "&iss=" + url.QueryEscape(typed), false},
		{"empty", "&iss=", false},
		{"two", "&iss=" + url.QueryEscape(idp.srv.URL) + "&iss=" + url.QueryEscape("https://other.example.com"), false},
		{"right", "&iss=" + url.QueryEscape(idp.srv.URL), true},
		{"none", "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			idp.lastTokenForm = nil
			state, nonce, _, cookie := startFlow(t, h, database, "myidp")
			idp.nonce = nonce
			resp := doOAuthGet(t, h, "/auth/oauth/callback?code=c&state="+state+c.query, map[string]string{"Cookie": cookie})
			signedIn := false
			for _, got := range resp.Cookies() {
				signedIn = signedIn || (got.Name == "username" && got.Value != "")
			}
			loc := resp.Header.Get("Location")
			if signedIn != c.ok || (idp.lastTokenForm != nil) != c.ok || strings.Contains(loc, "error=") == c.ok {
				t.Fatalf("signed in %v, code sent %v, ended at %s", signedIn, idp.lastTokenForm != nil, loc)
			}
		})
	}
}

func mustExecSQL(t *testing.T, database *sql.DB, query string) {
	t.Helper()
	if _, err := database.Exec(query); err != nil {
		t.Fatal(err)
	}
}
