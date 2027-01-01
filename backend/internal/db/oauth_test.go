package db

import (
	"context"
	"testing"
)

// The first-user privilege is decided INSIDE the insert statement (atomic
// INSERT...SELECT), so the first OAuth login becomes instance admin and every
// later one never can. The old count-then-insert pattern raced: two
// concurrent first logins could both mint instance_admin=1.
func TestCreateOAuthUserFirstUserAtomic(t *testing.T) {
	database := testDB(t)
	migrate(t, database)
	ctx := context.Background()

	id1, admin1, err := CreateOAuthUser(ctx, database, "sso-first", nil, ProviderRef{Name: "github", Issuer: "https://idp.example.com"}, "111", "Member")
	if err != nil {
		t.Fatalf("CreateOAuthUser first: %v", err)
	}
	if id1 == 0 || !admin1 {
		t.Fatalf("first oauth user = (id %d, admin %v), want admin true", id1, admin1)
	}

	id2, admin2, err := CreateOAuthUser(ctx, database, "sso-second", nil, ProviderRef{Name: "github", Issuer: "https://idp.example.com"}, "222", "Member")
	if err != nil {
		t.Fatalf("CreateOAuthUser second: %v", err)
	}
	if admin2 {
		t.Error("second oauth user must not be instance admin")
	}

	var stored int
	if err := database.QueryRowContext(ctx,
		`SELECT instance_admin FROM users WHERE id = ?`, id1).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if stored != 1 {
		t.Errorf("first user instance_admin column = %d, want 1", stored)
	}
	if err := database.QueryRowContext(ctx,
		`SELECT instance_admin FROM users WHERE id = ?`, id2).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if stored != 0 {
		t.Errorf("second user instance_admin column = %d, want 0", stored)
	}
}

func TestIdentitiesBelongToAnIssuer(t *testing.T) {
	database, _ := backupFixture(t)
	ctx := t.Context()
	const here, there = "https://idp.example.com/app/", "https://other.example.com"
	// As an earlier release left it: a link without an issuer.
	if _, err := database.Exec(`INSERT INTO users (id, username) VALUES (1, 'robin');
		INSERT INTO sso_connections (user_id, env_provider, issuer, subject) VALUES (1, 'sso', '', '1')`); err != nil {
		t.Fatal(err)
	}
	u, err := GetUserByOAuthID(ctx, database, ProviderRef{Name: "sso", Issuer: here}, "1")
	if err != nil || u == nil {
		t.Fatalf("link without an issuer: %+v, %v", u, err)
	}
	if u, err := GetUserByOAuthID(ctx, database, ProviderRef{Name: "sso", Issuer: there}, "1"); err != nil || u != nil {
		t.Fatalf("the same subject of another issuer signs in as %+v, %v", u, err)
	}
	if u, err := GetUserByOAuthID(ctx, database, ProviderRef{Name: "sso", Issuer: "https://idp.example.com/app/.well-known/openid-configuration"}, "1"); err != nil || u == nil {
		t.Fatalf("the same issuer written differently: %+v, %v", u, err)
	}
	// Someone else may have that subject at the other issuer.
	if _, _, err := CreateOAuthUser(ctx, database, "sam", nil, ProviderRef{Name: "sso", Issuer: there}, "1", "Member"); err != nil {
		t.Fatal(err)
	}
	if u, err := GetUserByOAuthID(ctx, database, ProviderRef{Name: "sso", Issuer: there}, "1"); err != nil || u == nil || u.Username != "sam" {
		t.Fatalf("sam = %+v, %v", u, err)
	}
}
