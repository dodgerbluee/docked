package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// openOld makes a database the way installations from before migration 5 got
// theirs: their users table did not allow an account without a password.
func openOld(t *testing.T, path string) {
	t.Helper()
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	execOK(t, database, `CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL, email TEXT, role TEXT DEFAULT 'Administrator', password_changed INTEGER DEFAULT 0,
		instance_admin INTEGER DEFAULT 0, verification_token TEXT, last_login DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)`)
	migrateTo(t, database, 22)
	migrateTo(t, database, 22) // every later start adds a few unused things

	for _, stmt := range []string{
		`INSERT INTO users (id, username, password_hash) VALUES (1, 'robin', 'h'), (2, 'kim', 'h')`,
		`INSERT INTO runners (id, user_id, name, url, api_key) VALUES (1, 1, 'shed', 'http://shed.example.com', 'k')`,
		`INSERT INTO deployed_images (id, user_id, image_repo, image_tag, image_digest) VALUES (7, 1, 'nginx', '1.27', 'sha256:a'), (8, 99, 'redis', '7', 'sha256:b')`,
		`INSERT INTO containers (id, user_id, runner_id, container_id, container_name, image_name, image_repo, deployed_image_id)
			VALUES (1, 1, 1, 'c1', 'web', 'nginx:1.27', 'nginx', 7), (2, 1, 1, 'c2', 'cache', 'redis:7', 'redis', 8)`,
		`INSERT INTO repository_access_tokens (id, user_id, provider, name, access_token) VALUES (3, 1, 'github', 'it''s "mine"', 't'), (9, 1, 'gitlab', 'gone', 't')`,
		`DELETE FROM repository_access_tokens WHERE id = 9`,
		`INSERT INTO registry_image_versions (user_id, image_repo, registry, repository, tag)
			VALUES (1, 'nginx', 'docker.io', 'nginx', '1.27'), (2, 'nginx', 'docker.io', 'nginx', '1.27')`,
		`INSERT INTO tracked_apps (id, user_id, name, image_name) VALUES (5, 1, 'App', 'app')`,
		`INSERT INTO tracked_app_upgrade_history (id, user_id, tracked_app_id, app_name, provider, repository, old_version, new_version)
			VALUES (1, 1, 5, 'App', 'github', 'o/app', '1', '2'), (2, 1, 404, 'Old app', 'docker', 'o/old', '1', '2')`,
		`INSERT INTO intents (id, user_id, name) VALUES (1, 1, 'Nightly')`,
		`INSERT INTO intent_executions (id, intent_id, user_id, trigger_type) VALUES (1, 1, 1, 'manual'), (2, 77, 1, 'manual')`,
		`INSERT INTO intent_execution_containers (execution_id, container_id, container_name, image_name, status)
			VALUES (1, 'c1', 'web', 'nginx:1.27', 'upgraded'), (2, 'c1', 'web', 'nginx:1.27', 'upgraded')`,
		`INSERT INTO discord_notifications_sent (user_id, deduplication_key, notification_type) VALUES (1, 'k', 'update'), (99, 'k', 'update')`,
	} {
		execOK(t, database, stmt)
	}
}

// migrateTo is a start of the release whose last migration was this one.
func migrateTo(t *testing.T, database *sql.DB, version int) {
	t.Helper()
	all := migrations
	defer func() { migrations = all }()
	migrations = nil
	for _, m := range all {
		if m.version <= version {
			migrations = append(migrations, m)
		}
	}
	migrate(t, database)
}

func TestForeignKeysOfAnOldDatabaseAreRepaired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")
	openOld(t, path)
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	broken := func() (n int) {
		if err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE sql LIKE '%users_old%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if broken() < 5 {
		t.Fatalf("only %d tables point at users_old, so this is not an old database", broken())
	}
	if sound, err := ForeignKeysSound(t.Context(), database); sound || err != nil {
		t.Fatalf("an old database is sound = %v, %v", sound, err)
	}
	schema := func() string {
		rows, err := database.Query(`SELECT name || ':' || replace(replace(replace(sql, '"', ''), 'users_old', 'users'), ' ', '') FROM sqlite_master
			WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var all []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			all = append(all, s)
		}
		return strings.Join(all, "\n")
	}
	before := schema()
	migrateTo(t, database, 23)
	if broken() != 0 {
		t.Fatalf("%d tables still point at users_old", broken())
	}
	if after := schema(); after != before {
		t.Errorf("more than the foreign keys changed:\n%s\nwas\n%s", after, before)
	}
	migrate(t, database) // the next start
	if sound, err := ForeignKeysSound(t.Context(), database); !sound || err != nil {
		t.Fatalf("sound = %v, %v", sound, err)
	}
	database.Close()

	if database, err = OpenEnforced(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	for query, want := range map[string]string{
		`SELECT group_concat(id || image_repo) FROM deployed_images`:                                                   "7nginx",
		`SELECT group_concat(id || ':' || ifnull(deployed_image_id, '-')) FROM (SELECT * FROM containers ORDER BY id)`: "1:7,2:-",
		`SELECT id || name || access_token FROM repository_access_tokens`:                                              `3it's "mine"t`,
		`SELECT COUNT(*) FROM registry_image_versions`:                                                                 "2",
		`SELECT group_concat(app_name || ':' || ifnull(tracked_app_id, '-')) FROM tracked_app_upgrade_history`:         "App:5,Old app:-",
		`SELECT group_concat(id) FROM intent_executions`:                                                               "1",
		`SELECT COUNT(*) FROM intent_execution_containers`:                                                             "1",
		`SELECT COUNT(*) FROM discord_notifications_sent`:                                                              "1",
	} {
		var got string
		if err := database.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", query, got, err, want)
		}
	}

	// A deleted id is not used again.
	var id int64
	if err := database.QueryRow(`INSERT INTO repository_access_tokens (user_id, provider, name, access_token) VALUES (1, 'github', 'new', 't') RETURNING id`).Scan(&id); err != nil || id != 10 {
		t.Errorf("the new token has id %d, %v; want 10", id, err)
	}
	if _, err := database.Exec(`INSERT INTO deployed_images (user_id, image_repo, image_tag, image_digest) VALUES (99, 'x', '1', 'sha256:c')`); err == nil {
		t.Error("a row of an account that does not exist was accepted")
	}
	// The record of an upgrade outlives a runner deleted meanwhile.
	gone := int64(404)
	if _, err := InsertUpgradeHistory(t.Context(), database, &UpgradeHistoryInsert{UserID: 1, RunnerID: &gone, RunnerName: "Shed",
		ContainerID: "c1", ContainerName: "web", OldImage: "nginx:1.26", NewImage: "nginx:1.27"}); err != nil {
		t.Errorf("record an upgrade on a deleted runner: %v", err)
	}
	if n, err := DeleteUser(t.Context(), database, 1); err != nil || n != 1 {
		t.Fatalf("delete an account: %d, %v", n, err)
	}
	for _, table := range []string{"runners", "containers", "deployed_images", "intents", "upgrade_history", "repository_access_tokens"} {
		var n int
		if err := database.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%d rows left in %s, %v", n, table, err)
		}
	}
}

// Enforced foreign keys would turn a rebuild into a deletion of what points at
// the table, so the migration refuses and nothing changes.
func TestTablesAreNotRebuiltWhileForeignKeysAreEnforced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")
	openOld(t, path)
	database, err := OpenEnforced(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	tx, err := database.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck // nothing to keep
	if err := migrateForeignKeys(context.Background(), tx); err == nil || !strings.Contains(err.Error(), "must not be enforced") {
		t.Fatalf("migrate = %v", err)
	}
}
