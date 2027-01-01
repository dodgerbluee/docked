package main

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/secret"
)

func openAt(t *testing.T, path string) *sql.DB {
	t.Helper()
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func backups(t *testing.T, path string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "*.db"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestPrepareDatabaseBacksUpThenEncrypts(t *testing.T) {
	t.Cleanup(secret.Reset)
	t.Setenv(secret.KeyEnv, "")
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "users.db")
	database := openAt(t, path)
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	if got := backups(t, path); len(got) != 0 {
		t.Fatalf("a new database needs no backup, got %v", got)
	}

	// The database as the release before left it: plain text, one version behind.
	for _, stmt := range []string{
		`INSERT INTO users (id, username, password_hash) VALUES (1, 'gardener', 'hash')`,
		`INSERT INTO runners (user_id, name, url, api_key) VALUES (1, 'shed', 'http://runner.example.com', 'plain-runner-key')`,
		`INSERT INTO repository_access_tokens (user_id, provider, name, access_token) VALUES (1, 'github', 'GitHub', 'plain-token')`,
		`INSERT INTO discord_webhooks (user_id, webhook_url) VALUES (1, 'https://discord.example.com/plain-hook')`,
		`INSERT INTO oauth_providers (name, display_name, provider_type, client_id, client_secret, issuer_url) VALUES ('idp', 'IdP', 'generic_oidc', 'id', 'plain-secret', 'https://idp.example.com')`,
		`ALTER TABLE users DROP COLUMN disabled`,
		`DELETE FROM schema_migrations WHERE version >= 20`,
	} {
		if _, err := database.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	files := backups(t, path)
	if len(files) != 1 {
		t.Fatalf("backups = %v, want one", files)
	}
	copied := openAt(t, files[0])
	var key string
	if err := copied.QueryRow("SELECT api_key FROM runners").Scan(&key); err != nil || key != "plain-runner-key" {
		t.Fatalf("backup holds %q, %v", key, err)
	}

	if err := database.QueryRow("SELECT api_key FROM runners").Scan(&key); err != nil || !secret.Sealed(key) {
		t.Fatalf("stored runner key = %q, %v", key, err)
	}
	runner, err := db.GetRunnerByAPIKey(ctx, database, "plain-runner-key")
	if err != nil || runner == nil || runner.APIKey != "plain-runner-key" {
		t.Fatalf("runner by key = %+v, %v", runner, err)
	}
	tokens, err := db.GetRepositoryTokens(ctx, database, 1)
	if err != nil || len(tokens) != 1 || tokens[0].AccessToken != "plain-token" {
		t.Fatalf("tokens = %+v, %v", tokens, err)
	}
	hooks, err := db.GetEnabledDiscordWebhooks(ctx, database, 1)
	if err != nil || len(hooks) != 1 || hooks[0].WebhookURL != "https://discord.example.com/plain-hook" {
		t.Fatalf("webhooks = %+v, %v", hooks, err)
	}
	provider, err := db.GetOAuthProviderByName(ctx, database, "idp")
	if err != nil || provider.ClientSecret != "plain-secret" {
		t.Fatalf("provider = %+v, %v", provider, err)
	}

	// Another start changes nothing and makes no further backup.
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	if got := backups(t, path); len(got) != 1 {
		t.Fatalf("backups after a second start = %v", got)
	}

	// Without its key the server still starts and asks for the values again.
	if err := os.Remove(filepath.Join(filepath.Dir(path), secret.KeyFile)); err != nil {
		t.Fatal(err)
	}
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatalf("start with a lost key: %v", err)
	}
	if tokens, err := db.GetRepositoryTokens(ctx, database, 1); err != nil || tokens[0].AccessToken != "" {
		t.Fatalf("tokens with a lost key = %+v, %v", tokens, err)
	}
}

func TestResetPasswordCommand(t *testing.T) {
	t.Cleanup(secret.Reset)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "users.db")
	database := openAt(t, path)
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	id, err := db.CreateUser(ctx, database, "gardener", "lost", "Administrator", 1)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DBPath: path}
	run := func(input string, args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := runCommand(cfg, args, strings.NewReader(input), &out, &errOut)
		return code, out.String() + errOut.String()
	}
	if code, out := run("short\n", "reset-password", "gardener"); code != 1 || !strings.Contains(out, "at least 10") {
		t.Fatalf("short password: %d %s", code, out)
	}
	if code, out := run("x\n", "reset-password", "nobody"); code != 1 || !strings.Contains(out, "no account named") {
		t.Fatalf("unknown account: %d %s", code, out)
	}
	if code, out := run("a brand new password\n", "reset-password", "gardener"); code != 0 {
		t.Fatalf("reset: %d %s", code, out)
	}
	u, err := db.GetUserByID(ctx, database, id)
	if ok, cerr := auth.CheckPassword(u.PasswordHash.String, "a brand new password"); err != nil || cerr != nil || !ok || u.TokenVersion != 1 {
		t.Fatalf("account after reset = %+v, %v", u, err)
	}
	if code, _ := run("", "bogus"); code != 2 {
		t.Fatalf("unknown command exit code = %d", code)
	}
}

// Old values must be gone from the files themselves, not only from the tables.
func TestCredentialsAreGoneFromTheFiles(t *testing.T) {
	t.Cleanup(secret.Reset)
	t.Setenv(secret.KeyEnv, "")
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "users.db")
	database := openAt(t, path)
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	canaries := func() (found []string) {
		for _, f := range []string{path, path + "-wal", path + "-shm"} {
			raw, _ := os.ReadFile(f)
			if bytes.Contains(raw, []byte("CANARY")) {
				found = append(found, filepath.Base(f))
			}
		}
		return found
	}
	seed := func() {
		t.Helper()
		for i := range 200 {
			if _, err := database.Exec(`INSERT INTO runners (user_id, name, url, api_key) VALUES (1, ?, 'http://runner.example.com', ?)`,
				i, "CANARY-"+strings.Repeat("k", 100)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := database.Exec("DELETE FROM runners WHERE id % 2 = 0"); err != nil {
			t.Fatal(err)
		}
	}

	seed()
	if len(canaries()) == 0 {
		t.Fatal("the test does not see plain text")
	}
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	if got := canaries(); got != nil {
		t.Fatalf("while running, plain text is in %v", got)
	}

	// Sealed by a build that did not clean up: the rows are fine, the file is not.
	seed()
	if _, err := db.EncryptSecrets(ctx, database, nil); err != nil {
		t.Fatal(err)
	}
	if len(canaries()) == 0 {
		t.Fatal("the test does not see traces")
	}
	if _, err := database.Exec("DELETE FROM settings WHERE key = 'secrets_scrubbed'"); err != nil {
		t.Fatal(err)
	}
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	if got := canaries(); got != nil {
		t.Fatalf("after cleaning a sealed database, plain text is in %v", got)
	}
	database.Close()
	if got := canaries(); got != nil {
		t.Fatalf("after a stop, plain text is in %v", got)
	}
}

func TestAWrongKeyIsReported(t *testing.T) {
	t.Cleanup(secret.Reset)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "users.db")
	database := openAt(t, path)
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	t.Setenv(secret.KeyEnv, "the right key")
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO runners (user_id, name, url, api_key) VALUES (1, 'shed', 'http://runner.example.com', 'plain')`); err != nil {
		t.Fatal(err)
	}
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logged.String(), "is not the one") {
		t.Fatal("the right key is reported as wrong")
	}
	t.Setenv(secret.KeyEnv, "another key")
	if err := prepareDatabase(ctx, database, path, ""); err != nil {
		t.Fatalf("a wrong key must not stop the server: %v", err)
	}
	if !strings.Contains(logged.String(), "is not the one") || !strings.Contains(logged.String(), `"unreadable":1`) {
		t.Fatalf("log = %s", logged.String())
	}
}

func TestTheServerEnforcesForeignKeys(t *testing.T) {
	t.Cleanup(secret.Reset)
	t.Setenv(secret.KeyEnv, "")
	path := filepath.Join(t.TempDir(), "users.db")
	insert := `INSERT INTO runners (user_id, name, url, api_key) VALUES (404, 'shed', 'http://runner.example.com', 'k')`
	database, err := openDatabase(t.Context(), path, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(insert); err == nil {
		t.Fatal("a runner of nobody was accepted")
	}
	database.Close()

	// A database that cannot be checked still opens, as before.
	plain := openAt(t, path)
	if _, err := plain.Exec(`CREATE TABLE extra (id INTEGER PRIMARY KEY, other INTEGER REFERENCES nowhere(id))`); err != nil {
		t.Fatal(err)
	}
	plain.Close()
	if database, err = openDatabase(t.Context(), path, ""); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(insert); err != nil {
		t.Fatalf("references are checked although one leads nowhere: %v", err)
	}
}
