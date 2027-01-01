package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/coder/websocket"
	"github.com/vektah/gqlparser/v2/ast"
	"golang.org/x/crypto/bcrypt"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/db"
)

func init() { auth.SlowDown = 0 }

func mustGQL(t *testing.T, r gqlResp) gqlResp {
	t.Helper()
	if len(r.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", r.Errors)
	}
	return r
}

func wantGQLError(t *testing.T, r gqlResp, text string) {
	t.Helper()
	if !r.hasErrorContaining(text) {
		t.Fatalf("errors = %+v, want %q", r.Errors, text)
	}
}

func TestRegistrationIsClosedByDefault(t *testing.T) {
	env := newTestEnv(t, true)
	register := `mutation { register(input: {username: "visitor", password: "a long password"}) { token } }`
	wantGQLError(t, env.gqlAs(t, "10.20.0.1", "", register, nil), "Creating accounts is turned off")
	if r := mustGQL(t, env.gql(t, "", `{ registrationOpen }`, nil)); string(r.Data["registrationOpen"]) != "false" {
		t.Fatalf("registrationOpen = %s", r.Data["registrationOpen"])
	}
	member := env.token(t, env.memberID, "member")
	open := `mutation { setAllowRegistration(allowed: true) { success } }`
	wantGQLError(t, env.gql(t, member, open, nil), "instance administrator required")
	mustGQL(t, env.gql(t, env.token(t, env.adminID, "admin"), open, nil))
	mustGQL(t, env.gqlAs(t, "10.20.0.1", "", register, nil))
}

func TestAdminManagesAccounts(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	create := `mutation($in: CreateUserInput!) { createUser(input: $in) { id name role instanceAdmin disabled hasPassword } }`
	wantGQLError(t, env.gql(t, env.token(t, env.memberID, "member"), create,
		map[string]any{"in": map[string]any{"username": "rosemary", "password": "a long password"}}), "instance administrator required")
	wantGQLError(t, env.gql(t, admin, create,
		map[string]any{"in": map[string]any{"username": "rosemary", "password": "short"}}), "at least 10 characters")
	r := mustGQL(t, env.gql(t, admin, create, map[string]any{"in": map[string]any{
		"username": "rosemary", "name": "Rosemary", "email": "rosemary@example.com", "password": "a long password"}}))
	var user struct {
		ID, Name, Role                       string
		InstanceAdmin, Disabled, HasPassword bool
	}
	if err := json.Unmarshal(r.Data["createUser"], &user); err != nil {
		t.Fatal(err)
	}
	if user.Name != "Rosemary" || user.Role != "MEMBER" || user.InstanceAdmin || user.Disabled || !user.HasPassword {
		t.Fatalf("created user = %+v", user)
	}
	wantGQLError(t, env.gql(t, admin, create,
		map[string]any{"in": map[string]any{"username": "other", "email": "rosemary@example.com", "password": "a long password"}}),
		"Another account uses that email")

	login := `mutation { login(input: {username: "rosemary", password: "a long password"}) { token } }`
	r = mustGQL(t, env.gqlAs(t, "10.20.0.2", "", login, nil))
	var session struct{ Token string }
	_ = json.Unmarshal(r.Data["login"], &session)

	update := `mutation($id: ID!, $in: UpdateUserInput!) { updateUser(id: $id, input: $in) { disabled role } }`
	mustGQL(t, env.gql(t, admin, update, map[string]any{"id": user.ID, "in": map[string]any{"disabled": true}}))
	if r := env.gql(t, session.Token, `{ me { id } }`, nil); len(r.Errors) == 0 {
		t.Fatal("disabling must end the session")
	}
	wantGQLError(t, env.gqlAs(t, "10.20.0.2", "", login, nil), "invalid username or password")
	mustGQL(t, env.gql(t, admin, update, map[string]any{"id": user.ID, "in": map[string]any{"disabled": false}}))
	mustGQL(t, env.gqlAs(t, "10.20.0.2", "", login, nil))
}

func TestLastInstanceAdminStays(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	vars := map[string]any{"id": env.adminID}
	for _, m := range []string{
		`mutation($id: ID!) { setUserRole(userId: $id, role: MEMBER) { success } }`,
		`mutation($id: ID!) { updateUser(id: $id, input: {instanceAdmin: false}) { id } }`,
		`mutation($id: ID!) { updateUser(id: $id, input: {disabled: true}) { id } }`,
	} {
		wantGQLError(t, env.gql(t, admin, m, vars), "only instance admin")
	}
	wantGQLError(t, env.gql(t, admin, `mutation { deleteAccount(currentPassword: "adminpass") { success } }`, nil), "only instance admin")
	// The refused changes left the session and the account as they were.
	mustGQL(t, env.gql(t, admin, `{ me { id } }`, nil))
}

func TestOwnProfileAndAccount(t *testing.T) {
	env := newTestEnv(t, true)
	member := env.token(t, env.memberID, "member")
	profile := `mutation($in: UpdateProfileInput!) { updateProfile(input: $in) { username token } }`
	mustGQL(t, env.gql(t, member, profile, map[string]any{"in": map[string]any{"name": "Basil"}}))
	wantGQLError(t, env.gql(t, member, profile, map[string]any{"in": map[string]any{"email": "basil@example.com"}}), "Enter your current password")
	wantGQLError(t, env.gql(t, member, profile,
		map[string]any{"in": map[string]any{"username": "basil", "currentPassword": "wrong"}}), "current password is incorrect")
	mustGQL(t, env.gql(t, member, profile, map[string]any{"in": map[string]any{
		"username": "basil", "email": "basil@example.com", "currentPassword": "memberpass"}}))
	r := mustGQL(t, env.gql(t, member, `{ me { username name email } }`, nil))
	if got := string(r.Data["me"]); got != `{"username":"basil","name":"Basil","email":"basil@example.com"}` {
		t.Fatalf("me = %s", got)
	}
	wantGQLError(t, env.gql(t, member, `mutation { disconnectSSO(currentPassword: "memberpass") { success } }`, nil), "not connected to single sign-on")
	env.addProvider(t)
	env.connect(t, env.adminID, 7, "https://one.example.com", "1")
	if _, err := env.database.Exec("UPDATE users SET password_hash = NULL WHERE id = ?", env.adminID); err != nil {
		t.Fatal(err)
	}
	wantGQLError(t, env.gql(t, env.token(t, env.adminID, "admin"), `mutation { disconnectSSO(currentPassword: "adminpass") { success } }`, nil), "only way into this account")
	wantGQLError(t, env.gql(t, member, `mutation { deleteAccount(currentPassword: "nope") { success } }`, nil), "incorrect")
	mustGQL(t, env.gql(t, member, `mutation { deleteAccount(currentPassword: "memberpass") { success } }`, nil))
	if u, err := db.GetUserByID(context.Background(), env.database, env.memberID); err != nil || u != nil {
		t.Fatalf("account after delete = %+v, %v", u, err)
	}
}

// A password from an earlier release keeps working and is stored in the new
// format at the next sign-in, without ending sessions.
func TestOlderPasswordIsUpgradedAtSignIn(t *testing.T) {
	env := newTestEnv(t, true)
	old, err := bcrypt.GenerateFromPassword([]byte("old1"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.database.Exec("UPDATE users SET password_hash = ? WHERE id = ?", string(old), env.memberID); err != nil {
		t.Fatal(err)
	}
	before := env.token(t, env.memberID, "member")
	login := `mutation { login(input: {username: "member", password: "old1"}) { token } }`
	mustGQL(t, env.gqlAs(t, "10.20.0.3", "", login, nil))
	u, _ := db.GetUserByID(context.Background(), env.database, env.memberID)
	if !strings.HasPrefix(u.PasswordHash.String, "$argon2id$") {
		t.Fatalf("hash after sign-in = %q", u.PasswordHash.String)
	}
	mustGQL(t, env.gql(t, before, `{ me { id } }`, nil))
	mustGQL(t, env.gqlAs(t, "10.20.0.3", "", login, nil))
}

func TestSavedSecretsNeedToBeEnteredAgainForANewAddress(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	id, err := db.CreateRunner(context.Background(), env.database, env.adminID, "shed", "http://runner.example.com:7777", "runner-key")
	if err != nil {
		t.Fatal(err)
	}
	update := `mutation($id: ID!, $in: UpdateRunnerInput!) { updateRunner(id: $id, input: $in) { url } }`
	wantGQLError(t, env.gql(t, admin, update, map[string]any{"id": id,
		"in": map[string]any{"url": "http://elsewhere.example.com"}}), "Enter the API key again")
	mustGQL(t, env.gql(t, admin, update, map[string]any{"id": id, "in": map[string]any{"name": "garden", "url": "http://runner.example.com:7777"}}))
	mustGQL(t, env.gql(t, admin, update, map[string]any{"id": id,
		"in": map[string]any{"url": "http://elsewhere.example.com", "apiKey": "runner-key"}}))
}

func TestCookieSession(t *testing.T) {
	env := newTestEnv(t, true)
	jwt := env.token(t, env.adminID, "admin")
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}

	call := func(c *http.Client, method, path, bearer string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, env.ts.URL+path, strings.NewReader(`{"query":"{ me { username } }"}`))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body := map[string]any{}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return resp.StatusCode, body
	}

	status, body := call(browser, http.MethodPost, "/api/auth/session", jwt)
	marker, _ := body["session"].(string)
	if status != http.StatusOK || !strings.HasPrefix(marker, "session.") || body["expiresAt"] == nil {
		t.Fatalf("start session = %d %v", status, body)
	}
	signedIn := func(c *http.Client, bearer string) bool {
		_, body := call(c, http.MethodPost, "/graphql", bearer)
		return body["errors"] == nil
	}
	if !signedIn(browser, marker) {
		t.Fatal("cookie and marker together must be signed in")
	}
	if signedIn(browser, "") || signedIn(browser, "session."+strings.Repeat("0", 32)) {
		t.Fatal("the cookie alone must not sign in a request from another site")
	}
	if signedIn(http.DefaultClient, marker) {
		t.Fatal("the marker alone must be worthless")
	}
	if !signedIn(http.DefaultClient, jwt) {
		t.Fatal("API clients keep using their token")
	}

	// The same pair opens a web socket.
	socket := func(opts *websocket.DialOptions) string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		opts.Subprotocols = []string{"graphql-transport-ws"}
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(env.ts.URL, "http")+"/graphql", opts)
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"connection_init","payload":{"token":"`+marker+`"}}`)); err != nil {
			t.Fatal(err)
		}
		_, msg, err := c.Read(ctx)
		if err != nil {
			return err.Error()
		}
		return string(msg)
	}
	if got := socket(&websocket.DialOptions{HTTPClient: browser}); !strings.Contains(got, "connection_ack") {
		t.Fatalf("socket with cookie = %s", got)
	}
	if got := socket(&websocket.DialOptions{}); strings.Contains(got, "connection_ack") {
		t.Fatalf("socket without cookie = %s", got)
	}

	if status, body := call(browser, http.MethodDelete, "/api/auth/session", marker); status != http.StatusOK {
		t.Fatalf("end session = %d %v", status, body)
	}
	if signedIn(browser, marker) || signedIn(http.DefaultClient, jwt) {
		t.Fatal("ending the session must revoke its token")
	}
}

func TestGuessingOneAccountFromManyAddressesIsLimited(t *testing.T) {
	env := newTestEnv(t, true)
	if _, err := env.database.Exec("UPDATE users SET username = 'guessed' WHERE id = ?", env.memberID); err != nil {
		t.Fatal(err)
	}
	attempt := func(i int, password string) gqlResp {
		return env.gqlAs(t, "10.21.0."+string(rune('0'+i%10)), "",
			`mutation { login(input: {username: "guessed", password: "`+password+`"}) { token } }`, nil)
	}
	for i := range 20 {
		wantGQLError(t, attempt(i, "wrong"), "invalid username or password")
	}
	mustGQL(t, attempt(20, "memberpass")) // 20 guesses keep nobody out yet
	if _, err := env.database.Exec("DELETE FROM known_addresses"); err != nil {
		t.Fatal(err)
	}
	for i := range 180 {
		wantGQLError(t, attempt(i, "wrong"), "invalid username or password")
	}
	wantGQLError(t, attempt(200, "memberpass"), "Too many failed sign-ins")
	mustGQL(t, env.gqlAs(t, "10.21.0.99", "", `mutation { login(input: {username: "admin", password: "adminpass"}) { token } }`, nil))
}

func (e *testEnv) login(t *testing.T, c *http.Client, address, username, password string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", address)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestABrowserThatSignedInBeforeStaysWelcome(t *testing.T) {
	env := newTestEnv(t, true)
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	if got := env.login(t, browser, "198.51.100.1", "member", "memberpass"); got != http.StatusOK {
		t.Fatalf("first sign-in = %d", got)
	}
	for i := range 200 {
		env.login(t, http.DefaultClient, fmt.Sprintf("192.0.2.%d", i), "member", "a guess")
	}
	if got := env.login(t, http.DefaultClient, "192.0.2.200", "member", "memberpass"); got != http.StatusTooManyRequests {
		t.Fatalf("a stranger after 200 guesses = %d", got)
	}
	if got := env.login(t, browser, "192.0.2.201", "member", "memberpass"); got != http.StatusOK {
		t.Fatalf("the known browser at a new address = %d", got)
	}
	if got := env.login(t, http.DefaultClient, "198.51.100.1", "member", "memberpass"); got != http.StatusOK {
		t.Fatalf("the known address without the cookie = %d", got)
	}
}

// The test server sits behind a proxy nobody configured, so these addresses are
// as good as invented.
func TestAFloodOfInventedAddressesDoesNotRefuseEveryone(t *testing.T) {
	env := newTestEnv(t, true)
	if got := env.login(t, http.DefaultClient, "198.51.100.1", "member", "memberpass"); got != http.StatusOK {
		t.Fatalf("first sign-in = %d", got)
	}
	for i := range 4000 {
		req, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/api/auth/login", strings.NewReader("{}"))
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.%d.%d", i/250, i%250+1))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	if got := env.login(t, http.DefaultClient, "198.51.100.1", "member", "memberpass"); got != http.StatusOK {
		t.Errorf("a known address = %d", got)
	}
	if got := env.login(t, http.DefaultClient, "198.51.100.2", "admin", "adminpass"); got != http.StatusOK {
		t.Errorf("a new address = %d", got)
	}
}

func TestSignInRefusesLargeRequests(t *testing.T) {
	env := newTestEnv(t, true)
	if got := env.login(t, http.DefaultClient, "192.0.2.1", strings.Repeat("z", 1_000_000), "x"); got != http.StatusBadRequest {
		t.Errorf("a 1 MB username = %d, want 400", got)
	}
	if got := env.login(t, http.DefaultClient, "192.0.2.1", strings.Repeat("z", 101), "x"); got != http.StatusUnauthorized {
		t.Errorf("a 101-letter username = %d, want 401", got)
	}
	big := `mutation { login(input: {username: "` + strings.Repeat("z", 100_000) + `", password: "x"}) { token } }`
	wantGQLError(t, env.gqlAs(t, "192.0.2.2", "", big, nil), "too large")
	// Signed in, a large request is still fine.
	filler := "# " + strings.Repeat("z", 100_000) + "\n"
	mustGQL(t, env.gql(t, env.token(t, env.adminID, "admin"), filler+"{ me { id } }", nil))
}

func TestNewNamesMayNotDifferInCaseAlone(t *testing.T) {
	env := newTestEnv(t, true)
	admin, member := env.token(t, env.adminID, "admin"), env.token(t, env.memberID, "member")
	create := `mutation($n: String!) { createUser(input: {username: $n, password: "long enough"}) { id } }`
	wantGQLError(t, env.gql(t, admin, create, map[string]any{"n": "MEMBER"}), "taken")
	wantGQLError(t, env.gql(t, admin, create, map[string]any{"n": strings.Repeat("n", 101)}), "at most 100")
	for _, name := range []string{"line\nbreak", "zero\x00byte", "right\u202eleft"} {
		wantGQLError(t, env.gql(t, admin, create, map[string]any{"n": name}), "control characters")
	}
	rename := `mutation($n: String!) { updateUsername(input: {newUsername: $n, password: "memberpass"}) { success } }`
	wantGQLError(t, env.gql(t, member, rename, map[string]any{"n": "Admin"}), "taken")
	wantGQLError(t, env.gql(t, member, rename, map[string]any{"n": "mem\tber"}), "control characters")
	mustGQL(t, env.gql(t, member, rename, map[string]any{"n": "Member"}))
	openRegistration(t, env)
	wantGQLError(t, env.gqlAs(t, "192.0.2.5", "", `mutation { register(input: {username: "ADMIN", password: "long enough"}) { token } }`, nil), "already exists")

	// A pair from an earlier release keeps working, and can still be edited.
	hash, _ := auth.HashPassword("twin password")
	id, err := db.CreateUser(t.Context(), env.database, "aDmin", hash, "Member", 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, password := range map[string]string{"aDmin": "twin password", "admin": "adminpass"} {
		if got := env.login(t, http.DefaultClient, "192.0.2.6", name, password); got != http.StatusOK {
			t.Errorf("sign in as %s = %d", name, got)
		}
	}
	mustGQL(t, env.gql(t, admin, `mutation($id: ID!) { updateUser(id: $id, input: {username: "aDmin", name: "Twin"}) { id } }`,
		map[string]any{"id": strconv.FormatInt(id, 10)}))
}

func TestStrangersLearnNothingAfterSetup(t *testing.T) {
	ask := func(env *testEnv, token string) (exists, regenerate gqlResp) {
		return env.gqlAs(t, "192.0.2.7", token, `{ userExists(username: "Admin") }`, nil),
			env.gqlAs(t, "192.0.2.7", token, `mutation { regenerateInstanceAdminToken(username: "admin") { success error } }`, nil)
	}
	env := newTestEnv(t, true)
	for _, token := range []string{"", env.token(t, env.memberID, "member")} {
		exists, regenerate := ask(env, token)
		if len(exists.Errors) == 0 || len(regenerate.Errors) == 0 {
			t.Fatalf("answered: %+v %+v", exists, regenerate)
		}
	}
	exists, regenerate := ask(env, env.token(t, env.adminID, "admin"))
	mustGQL(t, regenerate)
	if string(mustGQL(t, exists).Data["userExists"]) != "true" {
		t.Fatalf("admin = %+v", exists)
	}

	if _, err := env.database.Exec(`INSERT INTO oauth_providers (name, display_name, provider_type, client_id, client_secret, issuer_url, enabled)
		VALUES ('sso', 'Home SSO', 'generic_oidc', 'the-client', 's', 'https://idp.example.com', 1)`); err != nil {
		t.Fatal(err)
	}
	r := mustGQL(t, env.gqlAs(t, "192.0.2.7", "", `{ oauthProviders { name issuerUrl clientId scopes } }`, nil))
	if got := string(r.Data["oauthProviders"]); got != `[{"name":"Home SSO","issuerUrl":null,"clientId":null,"scopes":null}]` {
		t.Fatalf("providers = %s", got)
	}

	empty := newTestEnv(t, false)
	exists, _ = ask(empty, "")
	if string(mustGQL(t, exists).Data["userExists"]) != "false" {
		t.Fatalf("before setup = %+v", exists)
	}
}

func TestChangingAnIssuerAsksWhatItMeans(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	exec := func(q string) {
		t.Helper()
		if _, err := env.database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	issuer := func() string {
		var v string
		if err := env.database.QueryRow("SELECT issuer FROM sso_connections WHERE user_id = ?", env.memberID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	exec(`INSERT INTO oauth_providers (id, name, display_name, provider_type, client_id, client_secret, issuer_url) VALUES (1, 'sso', 'SSO', 'generic_oidc', 'c', 's', 'https://one.example.com/')`)
	env.connect(t, env.memberID, 1, "", "1")
	change := func(in map[string]any) gqlResp {
		in["clientSecret"], in["currentPassword"] = "s", "adminpass"
		return env.gql(t, admin, `mutation($in: UpdateSSOProviderInput!) { updateSSOProvider(id: "1", input: $in) { success } }`, map[string]any{"in": in})
	}
	mustGQL(t, change(map[string]any{"issuerUrl": "https://one.example.com"})) // only the slash
	wantGQLError(t, change(map[string]any{"issuerUrl": "https://two.example.com"}), "same provider")
	mustGQL(t, change(map[string]any{"issuerUrl": "https://two.example.com", "sameProvider": true}))
	if got := issuer(); got != "https://two.example.com" {
		t.Fatalf("after a move the link is for %q", got)
	}
	mustGQL(t, change(map[string]any{"issuerUrl": "https://three.example.com", "sameProvider": false}))
	if got := issuer(); got != "https://two.example.com" {
		t.Fatalf("the link followed to a different provider: %q", got)
	}
	// Not when the only instance admin would be left without a way in. An admin
	// without a password cannot ask for it, so this is one layer down.
	env.connect(t, env.adminID, 1, "https://three.example.com", "2")
	exec(`UPDATE users SET password_hash = NULL WHERE username = 'admin'`)
	wantGQLError(t, change(map[string]any{"issuerUrl": "https://four.example.com", "sameProvider": true}), "Your account has no password")
	below := func(address string, same bool) error {
		row, err := db.GetOAuthProviderByID(t.Context(), env.database, 1)
		if err != nil {
			t.Fatal(err)
		}
		return db.ChangeOAuthProvider(t.Context(), env.database, env.adminID, row, map[string]any{"issuer_url": address}, &same, db.EnvProvider{})
	}
	if err := below("https://four.example.com", false); err == nil || !strings.Contains(err.Error(), "Set a password for an instance admin first") {
		t.Fatalf("the last way in: %v", err)
	}
	if err := below("https://four.example.com", true); err != nil {
		t.Fatal(err)
	}
	// Two people have the same id at two providers: they cannot be at one.
	env.connect(t, env.adminID, 1, "https://four.example.com", "1")
	if err := below("https://two.example.com", true); err == nil || !strings.Contains(err.Error(), "more than one provider") {
		t.Fatalf("two people with one id: %v", err)
	}
}

func TestANewProviderAsksAboutTheAccountsOfTheEnvironment(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	exec := func(q string) {
		t.Helper()
		if _, err := env.database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	providerID := func() (id int64) {
		t.Helper()
		if err := env.database.QueryRow("SELECT id FROM oauth_providers WHERE name = 'sso'").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	member := func(issuer string) *db.UserRow {
		t.Helper()
		u, err := db.GetUserByOAuthID(t.Context(), env.database, db.ProviderRef{ID: providerID(), Name: "sso", Issuer: issuer}, "1")
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	create := func(issuer string, same any) gqlResp {
		in := map[string]any{"name": "sso", "displayName": "SSO", "providerType": "generic_oidc", "clientId": "c", "clientSecret": "s", "issuerUrl": issuer, "currentPassword": "adminpass"}
		if same != nil {
			in["sameProvider"] = same
		}
		return env.gql(t, admin, `mutation($in: CreateSSOProviderInput!) { createSSOProvider(input: $in) { success } }`, map[string]any{"in": in})
	}
	remove := func() gqlResp {
		return env.gql(t, admin, `mutation($id: ID!) { deleteSSOProvider(id: $id) { success } }`, map[string]any{"id": providerID()})
	}

	// The provider was set in the environment, before issuers were recorded.
	exec(`INSERT INTO sso_connections (user_id, env_provider, issuer, subject) SELECT id, 'sso', '', '1' FROM users WHERE username = 'member'`)
	wantGQLError(t, create("https://one.example.com", nil), "same provider")
	mustGQL(t, create("https://one.example.com", false))
	if u := member("https://one.example.com"); u != nil {
		t.Fatalf("a different provider got the account of %s", u.Username)
	}
	mustGQL(t, remove())
	mustGQL(t, create("https://one.example.com", true))
	if member("https://one.example.com") == nil {
		t.Fatal("the same provider lost its account")
	}

	// Removed and added again, it is connected to nobody, so nothing is asked.
	mustGQL(t, remove())
	mustGQL(t, create("https://one.example.com/", nil))
	if u := member("https://one.example.com"); u != nil {
		t.Fatalf("adding it again connected %s", u.Username)
	}
	mustGQL(t, remove())
	mustGQL(t, create("https://two.example.com", nil))

	// The last way in for the instance admins stays.
	env.connect(t, env.adminID, providerID(), "https://two.example.com", "2")
	exec(`UPDATE users SET password_hash = NULL WHERE username = 'admin'`)
	wantGQLError(t, remove(), "Set a password for an instance admin first")
	off := fmt.Sprintf(`mutation { updateSSOProvider(id: %d, input: {enabled: false}) { success } }`, providerID())
	wantGQLError(t, env.gql(t, admin, off, nil), "Set a password for an instance admin first")

	// With another admin around, still not one's own.
	exec(`UPDATE users SET instance_admin = 1 WHERE username = 'member'`)
	wantGQLError(t, remove(), "This is your only way to sign in")
	wantGQLError(t, env.gql(t, admin, off, nil), "This is your only way to sign in")
	mustGQL(t, env.gql(t, env.token(t, env.memberID, "member"), off, nil))
}

func TestAPasswordChangeEndsWhatIsPending(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	pending := func() (n int) {
		if err := env.database.QueryRow(`SELECT (SELECT COUNT(*) FROM runner_enrollment_tokens WHERE user_id = ?1 AND used = 0)
			+ (SELECT COUNT(*) FROM oauth_pending_links WHERE user_id = ?1) + (SELECT COUNT(*) FROM oauth_states WHERE link_user_id = ?1) + (SELECT COUNT(*) FROM known_addresses WHERE user_id = ?1)`,
			env.memberID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	id := strconv.FormatInt(env.memberID, 10)
	for _, change := range []struct{ name, mutation string }{
		{"password by an admin", `mutation { updateUser(id: "` + id + `", input: {password: "a new long password", currentPassword: "adminpass"}) { id } }`},
		{"role", `mutation { updateUser(id: "` + id + `", input: {role: ADMINISTRATOR}) { id } }`},
		{"disabled", `mutation { updateUser(id: "` + id + `", input: {disabled: true}) { id } }`},
		{"own password", ""},
		{"deleted", `mutation { deleteUser(userId: "` + id + `") { success } }`},
	} {
		code, _, err := db.CreateEnrollmentToken(t.Context(), env.database, env.memberID)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.CreateOAuthLinkState(t.Context(), env.database, change.name, "v", "n", nil, db.ProviderRef{ID: 1, Name: "sso"}, env.memberID, 0); err != nil {
			t.Fatal(err)
		}
		if err := db.CreatePendingLink(t.Context(), env.database, change.name, db.PendingLink{UserID: env.memberID, Provider: db.ProviderRef{ID: 1, Name: "sso"}, Subject: "1"}); err != nil {
			t.Fatal(err)
		}
		if err := db.RememberAddress(t.Context(), env.database, env.memberID, "x"); err != nil {
			t.Fatal(err)
		}
		if n := pending(); n != 4 {
			t.Fatalf("%s: %d pending before", change.name, n)
		}
		if change.mutation != "" {
			mustGQL(t, env.gql(t, admin, change.mutation, nil))
		} else if err := db.UpdateUserPassword(t.Context(), env.database, env.memberID, "hash"); err != nil {
			t.Fatal(err)
		}
		if n := pending(); n != 0 {
			t.Errorf("%s: %d still pending", change.name, n)
		}
		if _, ok := db.ConsumeEnrollmentToken(t.Context(), env.database, code); ok {
			t.Errorf("%s: the runner code still works", change.name)
		}
	}
}

func TestTwoRequestsForOneName(t *testing.T) {
	env := newTestEnv(t, true)
	// Both passed the check before either was saved.
	if _, err := db.CreateUserFull(t.Context(), env.database, "member", "h", nil, "Member", 0); err != db.ErrUsernameTaken {
		t.Errorf("create: %v", err)
	}
	name := "member"
	if err := db.UpdateUser(t.Context(), env.database, env.adminID, db.UserChanges{Username: &name}); err != db.ErrUsernameTaken {
		t.Errorf("rename: %v", err)
	}
}

func TestWrongPasswordsForConnectLeaveSignInAlone(t *testing.T) {
	env := newTestEnv(t, true)
	token := env.token(t, env.memberID, "member")
	call := func(method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, env.ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(text)
	}
	wrong := `{"provider":"sso","currentPassword":"wrong"}`
	for i := range 20 {
		if status, text := call(http.MethodPost, "/api/auth/oauth/connect", wrong); status != http.StatusForbidden {
			t.Fatalf("try %d = %d %s", i, status, text)
		}
	}
	if status, text := call(http.MethodPost, "/api/auth/oauth/connect", wrong); status != http.StatusTooManyRequests || !strings.Contains(text, "Too many tries") {
		t.Fatalf("try 21 = %d %s", status, text)
	}
	if status, _ := call(http.MethodGet, "/api/auth/oauth/login?provider=sso", ""); status == http.StatusTooManyRequests {
		t.Fatal("single sign-on is refused after wrong passwords in Settings")
	}
}

func TestOnePasswordPerRequest(t *testing.T) {
	env := newTestEnv(t, true)
	login := `login(input: {username: "nobody", password: "x"}) { token }`
	const refused = "only one operation that takes a password"
	for name, q := range map[string]string{
		"aliases":         `mutation { a: ` + login + ` b: ` + login + ` }`,
		"fragment twice":  `mutation { ...f x: ` + login + ` } fragment f on Mutation { y: ` + login + ` }`,
		"inline fragment": `mutation { a: ` + login + ` ... on Mutation { ... { b: ` + login + ` } } }`,
		"skipped":         `mutation { a: ` + login + ` ... on Mutation @skip(if: true) { b: ` + login + ` } }`,
		"mixed":           `mutation { a: ` + login + ` deleteAccount(currentPassword: "x") { success } }`,
	} {
		r := env.gqlAs(t, "10.30.0.1", "", q, nil)
		wantGQLError(t, r, refused)
		if len(r.Errors) != 1 {
			t.Errorf("%s: something ran: %+v", name, r.Errors)
		}
	}
	member := env.token(t, env.memberID, "member")
	change := `updatePassword(input: {currentPassword: "x", newPassword: "a long password"}) { success }`
	wantGQLError(t, env.gql(t, member, `mutation { a: `+change+` b: `+change+` }`, nil), refused)

	many := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, " a%d: registrationOpen", i)
		}
		return "{" + b.String() + " }"
	}
	mustGQL(t, env.gqlAs(t, "10.30.0.2", "", many(30), nil))
	wantGQLError(t, env.gqlAs(t, "10.30.0.2", "", many(31), nil), "too many fields")
	mustGQL(t, env.gql(t, member, many(31), nil))

	// Fragments that use each other twice would take hours to spell out.
	var bomb strings.Builder
	bomb.WriteString(`{ __schema { ...f0 } }`)
	for i := range 45 {
		fmt.Fprintf(&bomb, " fragment f%d on __Schema { ...f%d ...f%d }", i, i+1, i+1)
	}
	bomb.WriteString(" fragment f45 on __Schema { description }")
	wantGQLError(t, env.gqlAs(t, "10.30.0.3", "", bomb.String(), nil), "too complex")
}

func TestAWaitEndsWhenTheClientLeaves(t *testing.T) {
	env := newTestEnv(t, true)
	auth.SlowDown = time.Hour
	defer func() { auth.SlowDown = 0 }()
	graphqlBody := `{"query":"mutation { login(input: {username: \"member\", password: \"x\"}) { token } }"}`
	for i := range 20 {
		env.login(t, http.DefaultClient, fmt.Sprintf("192.0.2.%d", i), "member", "x")
	}
	for _, c := range []struct{ path, address, body string }{
		{"/api/auth/login", "198.51.100.7", `{"username":"member","password":"x"}`}, {"/graphql", "198.51.100.8", graphqlBody},
	} {
		// Ten from one address are all it may have waiting, so a second ten only
		// get in when the first have ended.
		for round := range 2 {
			ctx, leave := context.WithCancel(t.Context())
			results := make(chan int, 11)
			for range 11 {
				go func() {
					req, _ := http.NewRequestWithContext(ctx, http.MethodPost, env.ts.URL+c.path, strings.NewReader(c.body))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("X-Forwarded-For", c.address)
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						results <- 0
						return
					}
					resp.Body.Close()
					results <- resp.StatusCode
				}()
			}
			if got := <-results; got == 0 {
				t.Fatalf("%s round %d: nobody was told that the server is busy", c.path, round)
			}
			select {
			case got := <-results:
				t.Fatalf("%s round %d: a second one was refused (%d), so earlier ones still wait", c.path, round, got)
			case <-time.After(200 * time.Millisecond):
			}
			leave()
			for range 10 {
				<-results
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
}

func TestLargeQueriesAreNotKept(t *testing.T) {
	cache := smallQueries{lru.New[*ast.QueryDocument](maxCachedQueries)}
	small, large := "{ me { id } }", "# "+strings.Repeat("x", maxCachedQueryBytes)
	cache.Add(t.Context(), small, &ast.QueryDocument{})
	cache.Add(t.Context(), large, &ast.QueryDocument{})
	if _, ok := cache.Get(t.Context(), small); !ok {
		t.Error("a small query is not kept")
	}
	if _, ok := cache.Get(t.Context(), large); ok {
		t.Error("a large query is kept")
	}
}

// adminRoutes are all the ways to make an instance admin, to set someone's
// password or to choose who vouches for people at sign-in. own is the JSON of the acting admin's password, or empty.
var adminRoutes = map[string]func(env *testEnv, own string) (query string){
	"createUser": func(_ *testEnv, own string) string {
		return `mutation { createUser(input: {username: "second", password: "a long password", instanceAdmin: true` + own + `}) { id } }`
	},
	"updateUser, admin": func(env *testEnv, own string) string {
		return fmt.Sprintf(`mutation { updateUser(id: %d, input: {name: "Changed", instanceAdmin: true%s}) { id } }`, env.memberID, own)
	},
	"updateUser, password": func(env *testEnv, own string) string {
		return fmt.Sprintf(`mutation { updateUser(id: %d, input: {name: "Changed", password: "a long password"%s}) { id } }`, env.memberID, own)
	},
	"updateUser, own password": func(env *testEnv, own string) string {
		return fmt.Sprintf(`mutation { updateUser(id: %d, input: {name: "Changed", password: "a long password"%s}) { id } }`, env.adminID, own)
	},
	"setUserPassword": func(env *testEnv, own string) string {
		return fmt.Sprintf(`mutation { setUserPassword(userId: %d, newPassword: "a long password"%s) { success } }`, env.memberID, own)
	},
	"setUserRole": func(env *testEnv, own string) string {
		return fmt.Sprintf(`mutation { setUserRole(userId: %d, role: ADMINISTRATOR, instanceAdmin: true%s) { success } }`, env.memberID, own)
	},
}

func init() {
	adminRoutes["createSSOProvider"] = func(_ *testEnv, own string) string {
		return `mutation { createSSOProvider(input: {name: "new", displayName: "New", providerType: "generic_oidc", clientId: "c", clientSecret: "s", issuerUrl: "https://new.example.com", enabled: false` + own + `}) { success } }`
	}
	for name, field := range map[string]string{
		"type": `providerType: "authentik"`, "address": `issuerUrl: "https://two.example.com", clientSecret: "s"`,
		"client id": `clientId: "other"`, "secret": `clientSecret: "other"`,
		"role": `defaultRole: "Administrator"`, "on": `enabled: true`,
	} {
		adminRoutes["updateSSOProvider, "+name] = func(_ *testEnv, own string) string {
			return `mutation { updateSSOProvider(id: 7, input: {displayName: "Changed", ` + field + own + `}) { success } }`
		}
	}
}

// addProvider saves the provider those routes change. It is off.
func (env *testEnv) addProvider(t *testing.T) {
	t.Helper()
	if _, err := env.database.Exec(`INSERT INTO oauth_providers (id, name, display_name, provider_type, client_id, client_secret, issuer_url, default_role, enabled)
		VALUES (7, 'sso', 'SSO', 'generic_oidc', 'c', 's', 'https://one.example.com', 'Member', 0)`); err != nil {
		t.Fatal(err)
	}
}

// connect gives an account an identity at a saved provider.
func (env *testEnv) connect(t *testing.T, userID, providerID int64, issuer, subject string) {
	t.Helper()
	if _, err := env.database.Exec(`INSERT OR REPLACE INTO sso_connections (user_id, provider_id, issuer, subject) VALUES (?, ?, ?, ?)`, userID, providerID, issuer, subject); err != nil {
		t.Fatal(err)
	}
}

// accounts is everything about accounts and providers, to see that nothing has
// changed.
func (env *testEnv) accounts(t *testing.T) string {
	t.Helper()
	rows, err := env.database.Query("SELECT id, username, COALESCE(name, ''), COALESCE(password_hash, ''), role, instance_admin, disabled, token_version FROM users ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all strings.Builder
	for rows.Next() {
		var id, admin, disabled, version int64
		var username, name, hash, role string
		if err := rows.Scan(&id, &username, &name, &hash, &role, &admin, &disabled, &version); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&all, id, username, name, hash, role, admin, disabled, version)
	}
	var providers sql.NullString
	if err := env.database.QueryRow(`SELECT group_concat(id || name || display_name || provider_type || client_id || client_secret || issuer_url || default_role || enabled, x'0a') FROM oauth_providers`).Scan(&providers); err != nil {
		t.Fatal(err)
	}
	all.WriteString(providers.String)
	var connections string
	if err := env.database.QueryRow(`SELECT COALESCE(group_concat(user_id || ' ' || COALESCE(provider_id, env_provider) || ' ' || issuer || ' ' || subject, x'0a'), '') FROM sso_connections`).Scan(&connections); err != nil {
		t.Fatal(err)
	}
	all.WriteString(connections)
	return all.String()
}

func TestAdminsConfirmWithTheirPassword(t *testing.T) {
	for name, route := range adminRoutes {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t, true)
			env.addProvider(t)
			admin := env.token(t, env.adminID, "admin")
			before := env.accounts(t)
			refused := func(token, own, text string) {
				t.Helper()
				wantGQLError(t, env.gql(t, token, route(env, own), nil), text)
				if after := env.accounts(t); after != before {
					t.Fatalf("a refusal changed accounts:\n%s\nbefore:\n%s", after, before)
				}
			}
			refused(admin, "", "Enter your own current password")
			refused(admin, `, currentPassword: ""`, "Enter your own current password")
			refused(admin, `, currentPassword: "memberpass"`, "current password is incorrect")
			for range 19 {
				refused(admin, `, currentPassword: "nope"`, "current password is incorrect")
			}
			refused(admin, `, currentPassword: "adminpass"`, "Too many")
			// The limit is per session, so another one of the admin still works.
			other := env.token(t, env.adminID, "admin")
			withPassword := before
			var hash string
			if err := env.database.QueryRow("SELECT password_hash FROM users WHERE id = ?", env.adminID).Scan(&hash); err != nil {
				t.Fatal(err)
			}
			if _, err := env.database.Exec("UPDATE users SET password_hash = NULL WHERE id = ?", env.adminID); err != nil {
				t.Fatal(err)
			}
			before = env.accounts(t)
			refused(other, "", "Your account has no password")
			refused(other, `, currentPassword: "adminpass"`, "Ask another admin")
			if _, err := env.database.Exec("UPDATE users SET password_hash = ? WHERE id = ?", hash, env.adminID); err != nil {
				t.Fatal(err)
			}
			mustGQL(t, env.gql(t, other, route(env, `, currentPassword: "adminpass"`), nil))
			if env.accounts(t) == withPassword {
				t.Fatal("the right password changed nothing")
			}
		})
	}
}

func TestOrdinaryAdminChangesNeedNoPassword(t *testing.T) {
	env := newTestEnv(t, true)
	env.addProvider(t)
	admin := env.token(t, env.adminID, "admin")
	for _, q := range []string{
		`mutation { createUser(input: {username: "plain", password: "a long password", instanceAdmin: false}) { id } }`,
		`mutation { createUser(input: {username: "plain2", password: "a long password", role: ADMINISTRATOR}) { id } }`,
		fmt.Sprintf(`mutation { a: updateUser(id: %d, input: {disabled: true}) { id } b: updateUser(id: %d, input: {disabled: false}) { id } }`, env.memberID, env.memberID),
		// The form sends every field, so this is a new name.
		`mutation { updateSSOProvider(id: 7, input: {displayName: "Renamed", providerType: "generic_oidc", clientId: "c", issuerUrl: "https://one.example.com", scopes: "openid", defaultRole: "Member", autoRegister: false, enabled: false}) { success } }`,
		`mutation { updateSSOProvider(id: 7, input: {enabled: true, currentPassword: "adminpass"}) { success } }`,
		`mutation { updateSSOProvider(id: 7, input: {enabled: false}) { success } }`,
		// Likewise, an admin stays one without a password.
		fmt.Sprintf(`mutation { updateUser(id: %d, input: {name: "Admin", role: ADMINISTRATOR, instanceAdmin: true, password: ""}) { id } }`, env.adminID),
		fmt.Sprintf(`mutation { setUserRole(userId: %d, role: ADMINISTRATOR, instanceAdmin: true) { success } }`, env.adminID),
		fmt.Sprintf(`mutation { updateUser(id: %d, input: {instanceAdmin: true, currentPassword: "adminpass"}) { id } }`, env.memberID),
		fmt.Sprintf(`mutation { updateUser(id: %d, input: {instanceAdmin: false}) { id } }`, env.memberID),
		fmt.Sprintf(`mutation { setUserRole(userId: %d, role: MEMBER) { success } }`, env.memberID),
	} {
		mustGQL(t, env.gql(t, admin, q, nil))
	}
}

func TestOneConfirmedAdminChangePerRequest(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	before := env.accounts(t)
	twice := fmt.Sprintf(`mutation($in: UpdateUserInput!, $own: String) {
		a: updateUser(id: %d, input: $in) { id }
		b: setUserPassword(userId: %d, newPassword: "a long password", currentPassword: $own) { success } }`, env.memberID, env.memberID)
	wantGQLError(t, env.gql(t, admin, twice, map[string]any{
		"in": map[string]any{"instanceAdmin": true, "currentPassword": "x"}, "own": "x"}), "only one operation that takes a password")
	if env.accounts(t) != before {
		t.Fatal("something ran")
	}
}

func TestImportingAccountsAsksForThePassword(t *testing.T) {
	env := newTestEnv(t, true)
	auth.ResetLimits()
	post := func(token, own string, admin bool) (int, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"userData":          map[string]any{"username": "second", "password": "a long password", "instanceAdmin": admin},
			"verificationToken": "CODE-FROM-LOG", "currentPassword": own,
		})
		req, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/api/auth/create-user-with-config", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		// Not the limit per address of this route, but the one per session.
		importsFrom++
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", importsFrom))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(text)
	}
	if err := db.SetPendingToken(context.Background(), env.database, "instance_admin", "second", "CODE-FROM-LOG"); err != nil {
		t.Fatal(err)
	}
	before := env.accounts(t)
	token := env.token(t, env.adminID, "admin")
	refused := func(own string, status int, text string) {
		t.Helper()
		if got, body := post(token, own, true); got != status || !strings.Contains(body, text) {
			t.Fatalf("%d %s, want %d %q", got, body, status, text)
		}
		if env.accounts(t) != before {
			t.Fatal("a refusal changed accounts")
		}
	}
	refused("", 400, "Enter your own current password")
	for range 20 {
		refused("nope", 403, "current password is incorrect")
	}
	refused("adminpass", 429, "Too many tries")

	token = env.token(t, env.adminID, "admin")
	var hash string
	if err := env.database.QueryRow("SELECT password_hash FROM users WHERE id = ?", env.adminID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if _, err := env.database.Exec("UPDATE users SET password_hash = NULL WHERE id = ?", env.adminID); err != nil {
		t.Fatal(err)
	}
	before = env.accounts(t)
	refused("adminpass", 403, "Your account has no password")
	if _, err := env.database.Exec("UPDATE users SET password_hash = ? WHERE id = ?", hash, env.adminID); err != nil {
		t.Fatal(err)
	}
	// The refusals did not use up the code.
	if got, body := post(token, "adminpass", true); got != 200 {
		t.Fatalf("the right password: %d %s", got, body)
	}
	u, err := db.GetUserByUsername(context.Background(), env.database, "second")
	if err != nil || u == nil || u.InstanceAdmin != 1 {
		t.Fatalf("imported admin = %+v, %v", u, err)
	}
	if _, err := env.database.Exec("DELETE FROM users WHERE username = 'second'"); err != nil {
		t.Fatal(err)
	}
	before = env.accounts(t)
	if got, body := post(token, "", false); got != 400 || env.accounts(t) != before {
		t.Fatalf("an ordinary account without the password: %d %s", got, body)
	}
	if got, body := post(token, "adminpass", false); got != 200 {
		t.Fatalf("an ordinary account: %d %s", got, body)
	}
}

var importsFrom int

// ownRoutes are the changes to one's own account that need the password. They
// return the status, or 200, and the text of the answer.
var ownRoutes = map[string]func(env *testEnv, t *testing.T, token, password string) (int, string){
	"updatePassword": ownMutation(`mutation($p: String!) { updatePassword(input: {currentPassword: $p, newPassword: "a long password"}) { success } }`),
	"updateUsername": ownMutation(`mutation($p: String!) { updateUsername(input: {newUsername: "renamed", password: $p}) { success } }`),
	"profile, name":  ownMutation(`mutation($p: String!) { updateProfile(input: {username: "renamed", currentPassword: $p}) { success } }`),
	"profile, email": ownMutation(`mutation($p: String!) { updateProfile(input: {email: "new@example.com", currentPassword: $p}) { success } }`),
	"delete account": ownMutation(`mutation($p: String!) { deleteAccount(currentPassword: $p) { success } }`),
	"disconnect SSO": ownMutation(`mutation($p: String!) { disconnectSSO(currentPassword: $p) { success } }`),
	"connect to SSO": func(env *testEnv, t *testing.T, token, password string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/api/auth/oauth/connect", strings.NewReader(`{"provider":"sso","currentPassword":"`+password+`"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(text)
	},
}

func ownMutation(query string) func(env *testEnv, t *testing.T, token, password string) (int, string) {
	return func(env *testEnv, t *testing.T, token, password string) (int, string) {
		r := env.gql(t, token, query, map[string]any{"p": password})
		return http.StatusOK, fmt.Sprint(r.Errors)
	}
}

func TestOwnChangesCountPerSession(t *testing.T) {
	for name, route := range ownRoutes {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t, true)
			env.connectEveryone(t)
			thief, owner := env.token(t, env.memberID, "member"), env.token(t, env.memberID, "member")
			before := env.accounts(t)
			for i := range 20 {
				if _, text := route(env, t, thief, "nope"); !strings.Contains(text, "incorrect") {
					t.Fatalf("try %d: %s", i, text)
				}
			}
			if _, text := route(env, t, thief, "memberpass"); !strings.Contains(text, "Too many") {
				t.Fatalf("try 21: %s", text)
			}
			if env.accounts(t) != before {
				t.Fatal("a refusal changed the account")
			}
			// Connecting goes on to look for the provider, which is not set up.
			if _, text := route(env, t, owner, "memberpass"); text != "[]" && !strings.Contains(text, "not set up") {
				t.Fatalf("another session of the same account: %s", text)
			}
		})
	}
}

func TestOwnChangesAreRefusedWithoutAPassword(t *testing.T) {
	for name, route := range ownRoutes {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t, true)
			env.connectEveryone(t)
			if _, err := env.database.Exec("UPDATE users SET password_hash = NULL WHERE id = ?", env.memberID); err != nil {
				t.Fatal(err)
			}
			token, before := env.token(t, env.memberID, "member"), env.accounts(t)
			for _, password := range []string{"", "anything"} {
				_, text := route(env, t, token, password)
				if password == "" && name == "updateUsername" {
					if !strings.Contains(text, "password is required") {
						t.Errorf("no password sent: %s", text)
					}
				} else if !strings.Contains(text, "This account has no password") {
					t.Errorf("%q: %s", password, text)
				}
			}
			if env.accounts(t) != before {
				t.Error("the account changed")
			}
		})
	}
}

func TestDatabaseErrorsStayInTheLog(t *testing.T) {
	env := newTestEnv(t, true)
	admin := env.token(t, env.adminID, "admin")
	if _, err := env.database.Exec("DROP TABLE settings"); err != nil {
		t.Fatal(err)
	}
	r := env.gql(t, admin, `mutation { setAllowRegistration(allowed: true) { success } }`, nil)
	wantGQLError(t, r, "Something went wrong on the server")
	if r.hasErrorContaining("settings") || r.hasErrorContaining("SQL") {
		t.Errorf("the answer shows the database: %+v", r.Errors)
	}
}

func TestSignInsAndAccountChangesAreLogged(t *testing.T) {
	env := newTestEnv(t, true)
	var logged lockedBuffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	env.login(t, http.DefaultClient, "192.0.2.1", "admin", "adminpass")
	env.login(t, http.DefaultClient, "192.0.2.2", "typed-in-the-wrong-field", "invented-guess")
	setRole := `mutation($id: ID!) { setUserRole(userId: $id, role: MEMBER) { success } }`
	member := map[string]any{"id": strconv.FormatInt(env.memberID, 10)}
	mustGQL(t, env.gqlAs(t, "192.0.2.3", env.token(t, env.adminID, "admin"), setRole, member))
	wantGQLError(t, env.gqlAs(t, "192.0.2.4", env.token(t, env.memberID, "member"), setRole, member), "instance administrator required")
	own := `mutation { updatePassword(input: {currentPassword: "invented-guess", newPassword: "invented-password"}) { success } }`
	wantGQLError(t, env.gqlAs(t, "192.0.2.5", env.token(t, env.memberID, "member"), own, nil), "incorrect")

	text := logged.String()
	for _, want := range []string{
		fmt.Sprintf(`msg="signed in" address=192.0.2.1 userID=%d`, env.adminID),
		`msg="sign-in refused" address=192.0.2.2 reason=`,
		fmt.Sprintf(`msg="account change" action=setUserRole by=%d address=192.0.2.3 target=%d`, env.adminID, env.memberID),
		fmt.Sprintf(`msg="account change refused" action=setUserRole by=%d address=192.0.2.4`, env.memberID),
		fmt.Sprintf(`msg="account change refused" action=updatePassword by=%d address=192.0.2.5`, env.memberID),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the log lacks %s", want)
		}
	}
	for _, private := range []string{"wrong-field", "invented"} {
		if strings.Contains(text, private) {
			t.Errorf("the log has %q", private)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
}

// lockedBuffer takes lines of several requests at once.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
