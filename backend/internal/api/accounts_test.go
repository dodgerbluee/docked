package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"

	"github.com/dockedapp/backend/internal/db"
)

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
	wantGQLError(t, env.gql(t, member, `mutation { disconnectSSO { success } }`, nil), "only way into this account")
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
	wantGQLError(t, attempt(20, "memberpass"), "Too many failed sign-ins")
	mustGQL(t, env.gqlAs(t, "10.21.0.99", "", `mutation { login(input: {username: "admin", password: "adminpass"}) { token } }`, nil))
}
