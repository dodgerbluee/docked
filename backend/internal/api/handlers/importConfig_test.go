package handlers

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/db"
)

func TestImportUserConfigTakesAnExport(t *testing.T) {
	auth.SetSecret(authTestSecret)
	database, err := db.Open(filepath.Join(t.TempDir(), "users.db")) // the real tables, which refuse an app twice
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	h := newAuthTestRouter(database)
	from := seedUser(t, database, "robin", "password123", 0)
	to := seedUser(t, database, "kim", "password123", 0)
	token := func(id int64, name string) string {
		token, _, err := auth.GenerateTokens(id, name, "Member", 0)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	image, repo := "nginx", "example/app"
	for _, err := range []error{
		second(db.CreateTrackedApp(t.Context(), database, from, "Web", &image, nil, "docker", nil, nil, nil)),
		second(db.CreateTrackedApp(t.Context(), database, from, "App", nil, &repo, "github", nil, strPtr("1.2"), nil)),
		second(db.CreateDiscordWebhookFull(t.Context(), database, from, "https://discord.example.com/x", strPtr("Home"), nil, nil, nil, nil, nil, true)),
		db.UpdateBatchConfig(t.Context(), database, from, "docker-hub-pull", true, 90),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	_, body := doJSON(t, h, http.MethodGet, "/api/user/export-config", nil, token(from, "robin"))
	export, _ := body["data"].(map[string]any)

	if code, _ := doJSON(t, h, http.MethodPost, "/api/user/import-config", export, ""); code != http.StatusUnauthorized {
		t.Fatalf("without signing in = %d", code)
	}
	for _, want := range []struct{ added, known float64 }{{2, 0}, {0, 2}} {
		code, body := doJSON(t, h, http.MethodPost, "/api/user/import-config", export, token(to, "kim"))
		if code != http.StatusOK || body["appsAdded"] != want.added || body["appsKnown"] != want.known || body["webhooksLeftOut"] != 1.0 {
			t.Fatalf("import = %d %v, want %v", code, body, want)
		}
	}
	apps, err := db.GetAllTrackedApps(t.Context(), database, to)
	if err != nil || len(apps) != 2 {
		t.Fatalf("%d apps, %v", len(apps), err)
	}
	jobs, err := db.GetBatchConfigs(t.Context(), database, to)
	if err != nil || len(jobs) == 0 {
		t.Fatalf("jobs = %v, %v", jobs, err)
	}
	for _, job := range jobs {
		if job.JobType == "docker-hub-pull" && (job.Enabled != 1 || job.IntervalMinutes != 90) {
			t.Errorf("job = %+v", job)
		}
	}
}

func second(_ int64, err error) error { return err }

// A file with a mistake changes nothing, and nobody changes the whole server.
func TestImportUserConfigRefusesABadFile(t *testing.T) {
	auth.SetSecret(authTestSecret)
	database := newAuthTestDB(t)
	h := newAuthTestRouter(database)
	id := seedUser(t, database, "kim", "password123", 0)
	token, _, err := auth.GenerateTokens(id, "kim", "Member", 0)
	if err != nil {
		t.Fatal(err)
	}
	good := map[string]any{"name": "Web", "source_type": "docker", "image_name": "nginx"}
	for name, file := range map[string]map[string]any{
		"something else": {"hello": 1},
		"half an app":    {"trackedApps": []any{good, map[string]any{"name": "No image"}}},
		"an interval":    {"trackedApps": []any{good}, "generalSettings": map[string]any{"batchConfig": map[string]any{"docker-hub-pull": map[string]any{"enabled": true, "intervalMinutes": 0}}}},
	} {
		if code, body := doJSON(t, h, http.MethodPost, "/api/user/import-config", file, token); code != http.StatusBadRequest {
			t.Errorf("%s = %d %v", name, code, body)
		}
	}
	if apps, err := db.GetAllTrackedApps(t.Context(), database, id); err != nil || len(apps) != 0 {
		t.Errorf("a bad file added %d apps, %v", len(apps), err)
	}
	code, _ := doJSON(t, h, http.MethodPost, "/api/user/import-config", map[string]any{"generalSettings": map[string]any{"logLevel": "debug"}}, token)
	if level, err := db.GetSystemSetting(t.Context(), database, "log_level"); code != http.StatusOK || err != nil || (level != nil && *level == "debug") {
		t.Errorf("a member changed the log level of the server: %d, %v", code, err)
	}
}
