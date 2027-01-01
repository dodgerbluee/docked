package oauth

import (
	"path/filepath"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
)

func TestUserinfoMustBeAboutTheSamePerson(t *testing.T) {
	p := &Provider{Name: "sso", ProviderType: "generic_oidc"}
	signed := jwt.MapClaims{"sub": "1", "preferred_username": "robin"}
	if _, err := p.NormalizeUserInfo(map[string]any{"sub": "2", "email": "sam@example.com"}, signed); err == nil {
		t.Error("an answer about someone else is accepted")
	}
	u, err := p.NormalizeUserInfo(map[string]any{"sub": "1", "email": "robin@example.com"}, signed)
	if err != nil || u.Email != "robin@example.com" {
		t.Errorf("the same person = %+v, %v", u, err)
	}
	u, err = p.NormalizeUserInfo(map[string]any{"email": "sam@example.com"}, signed)
	if err != nil || u.ID != "1" || u.Email != "" {
		t.Errorf("an answer about nobody = %+v, %v", u, err)
	}
}

func TestAnIssuerFromTheEnvironmentCanMove(t *testing.T) {
	ctx := t.Context()
	database, err := db.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO users (id, username) VALUES (1, 'robin');
		INSERT INTO sso_connections (user_id, env_provider, issuer, subject) VALUES (1, 'sso', '', '1')`); err != nil {
		t.Fatal(err)
	}
	start := func(issuer, previous string) (signsIn bool) {
		t.Helper()
		if err := PrepareLinks(ctx, database, config.OAuthConfig{Enabled: true, Provider: "sso", IssuerURL: issuer, PreviousIssuerURL: previous}); err != nil {
			t.Fatal(err)
		}
		u, err := db.GetUserByOAuthID(ctx, database, db.ProviderRef{Name: "sso", Issuer: issuer}, "1")
		if err != nil {
			t.Fatal(err)
		}
		return u != nil
	}
	const one, two = "https://one.example.com/", "https://two.example.com"
	if !start(one, "") {
		t.Fatal("the link from an earlier release does not work")
	}
	if start(two, "") {
		t.Fatal("another issuer takes over the account")
	}
	if !start(two, "https://one.example.com") {
		t.Fatal("the link did not move with its provider")
	}
}
