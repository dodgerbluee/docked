package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/dockedapp/backend/internal/db"
)

const sessionSecret = "session-test-secret"

// token makes a web token of a session that began and was last used some time ago.
func token(t *testing.T, id string, started, used, left time.Duration) string {
	t.Helper()
	now := time.Now()
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, TokenClaims{
		UserID: 1, SessionStart: now.Add(-started).Unix(),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: "docked", Audience: jwt.ClaimStrings{"docked-users"}, ID: id,
			IssuedAt: jwt.NewNumericDate(now.Add(-used)), ExpiresAt: jwt.NewNumericDate(now.Add(left)),
		},
	}).SignedString([]byte(sessionSecret))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// visit makes one request with a session and returns the cookie it got, if any.
func visit(t *testing.T, id, raw string) *http.Cookie {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer "+markerPrefix+id)
	r.AddCookie(&http.Cookie{Name: sessionCookieName(id), Value: raw})
	w := httptest.NewRecorder()
	CookieSessions(http.HandlerFunc(RenewCookieSession)).ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookieName(id) {
			return c
		}
	}
	return nil
}

func near(got time.Time, want time.Duration) bool {
	d := time.Until(got) - want
	return d < 10*time.Second && d > -10*time.Second
}

func TestASessionLastsWhileItIsUsed(t *testing.T) {
	SetSecret(sessionSecret)
	id := strings.Repeat("a", 32)

	c := visit(t, id, token(t, id, 24*time.Hour, 6*time.Hour, 6*time.Hour))
	if c == nil {
		t.Fatal("a used session was not extended")
	}
	if !near(c.Expires, 12*time.Hour) || !c.HttpOnly {
		t.Fatalf("cookie = %+v, want 12 hours", c)
	}
	if _, _, _, err := ValidateTokenWithVersion(c.Value, sessionSecret); err != nil {
		t.Fatal(err)
	}
	if visit(t, id, token(t, id, time.Hour, time.Minute, 11*time.Hour)) != nil {
		t.Error("every request writes a new cookie")
	}
	// Seven days after signing in it ends, however much it is used.
	if c := visit(t, id, token(t, id, 7*24*time.Hour-2*time.Hour, 10*time.Hour, 2*time.Hour)); c == nil || !near(c.Expires, 2*time.Hour) {
		t.Errorf("near the end of seven days: %+v", c)
	}
	if c := visit(t, id, token(t, id, 7*24*time.Hour, 10*time.Hour, time.Minute)); c != nil {
		t.Errorf("after seven days: %+v", c)
	}
}

func TestASessionFromTheReleaseBeforeGoesOn(t *testing.T) {
	SetSecret(sessionSecret)
	raw, _, err := GenerateTokens(1, "robin", "Member", 0)
	if err != nil {
		t.Fatal(err)
	}
	claims, _ := readClaims(raw)
	if !near(claims.ExpiresAt.Time, 24*time.Hour) || claims.SessionStart != 0 {
		t.Fatalf("the token of an API client changed: %+v", claims)
	}
	c := visit(t, claims.ID, raw)
	if c == nil || !near(c.Expires, 12*time.Hour) {
		t.Fatalf("cookie = %+v", c)
	}
	if renewed, _ := readClaims(c.Value); renewed.ID != claims.ID || renewed.Username != "robin" {
		t.Fatalf("renewed = %+v", renewed)
	}
	// The same token in the header is an API client: nothing is written.
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer "+raw)
	w := httptest.NewRecorder()
	CookieSessions(http.HandlerFunc(RenewCookieSession)).ServeHTTP(w, r)
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("an API client got a cookie")
	}
}

func TestSigningOutEndsEveryTokenOfTheSession(t *testing.T) {
	database := signInDB(t)
	SetSecret(sessionSecret)
	id := strings.Repeat("b", 32)
	old := token(t, id, time.Hour, time.Hour, 11*time.Hour)
	c := visit(t, id, old)
	other := token(t, strings.Repeat("c", 32), time.Hour, time.Hour, 11*time.Hour)
	if err := db.RevokeToken(t.Context(), database, c.Value, 1, c.Expires.Unix()); err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]bool{c.Value: true, old: true, other: false} {
		if got, err := db.IsTokenRevoked(t.Context(), database, raw); err != nil || got != want {
			t.Errorf("revoked = %v, %v; want %v", got, err, want)
		}
	}
}

func TestAnOpenSocketFollowsItsSession(t *testing.T) {
	SetSecret(sessionSecret)
	id := strings.Repeat("d", 32)
	opened := token(t, id, 13*time.Hour, 13*time.Hour, -time.Hour)
	if _, _, err := ValidateConnection(opened, sessionSecret); err == nil {
		t.Fatal("an ended session keeps its socket")
	}
	if visit(t, id, token(t, id, 13*time.Hour, time.Hour, 11*time.Hour)) == nil {
		t.Fatal("not extended")
	}
	if uid, _, err := ValidateConnection(opened, sessionSecret); err != nil || uid != 1 {
		t.Fatalf("socket of a session in use: %d, %v", uid, err)
	}
	if _, _, _, err := ValidateTokenWithVersion(opened, sessionSecret); err == nil {
		t.Fatal("the old token works for ordinary requests")
	}
}

func TestANewSessionClearsTheOldCookie(t *testing.T) {
	SetSecret(sessionSecret)
	old, elsewhere := strings.Repeat("e", 32), strings.Repeat("f", 32)
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName(old), Value: token(t, old, time.Hour, time.Hour, time.Hour)})
	foreign, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, TokenClaims{UserID: 1, RegisteredClaims: jwt.RegisteredClaims{
		ID: elsewhere, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte("another server"))
	r.AddCookie(&http.Cookie{Name: sessionCookieName(elsewhere), Value: foreign})
	raw, _, _ := GenerateTokens(1, "robin", "Member", 1)
	w := httptest.NewRecorder()
	if _, _, ok := StartCookieSession(w, r, raw); !ok {
		t.Fatal("no session")
	}
	cleared := map[string]bool{}
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			cleared[c.Name] = true
		}
	}
	if len(cleared) != 1 || !cleared[sessionCookieName(old)] {
		t.Fatalf("cleared = %v, want only the old cookie of this server", cleared)
	}
}
