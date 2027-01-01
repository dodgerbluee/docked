package handlers

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/db"
)

// maxImportedApps is far more than anyone follows.
const maxImportedApps = 1000

// ImportUserConfig handles POST /user/import-config: it puts a file made by
// ExportUserConfig into the caller's own account. It only adds: an app that is
// tracked already stays as it is. What belongs to the whole server or to one
// device, the log level and the theme, is left out, and so are sources and webhooks, because
// the file does not have their keys and addresses.
func ImportUserConfig(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserID(r.Context())
		if !ok {
			runnerFail(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		file, ok := decodeJSONUpTo(w, r, 4<<20)
		if !ok {
			return
		}
		plan, err := readConfigFile(file)
		if err != nil {
			runnerFail(w, http.StatusBadRequest, err.Error())
			return
		}

		fail := func(err error) {
			slog.Error("import of settings failed", "userID", userID, "error", err.Error())
			runnerFail(w, http.StatusInternalServerError, "The import stopped halfway. Import the file again: what is there already is skipped.")
		}
		if plan.refreshingToggles != nil {
			if err := db.SetSetting(r.Context(), database, "refreshing_toggles_enabled", userID, fmt.Sprint(*plan.refreshingToggles)); err != nil {
				fail(err)
				return
			}
		}
		for _, job := range plan.jobs {
			if err := db.UpdateBatchConfig(r.Context(), database, userID, job.name, job.enabled, job.minutes); err != nil {
				fail(err)
				return
			}
		}
		existing, err := db.GetAllTrackedApps(r.Context(), database, userID)
		if err != nil {
			fail(err)
			return
		}
		// The table itself only refuses a second app with the same image.
		identity := func(source, image, repo string) string { return source + "\x00" + image + "\x00" + repo }
		have := map[string]bool{}
		for _, app := range existing {
			have[identity(app.SourceType, app.ImageName.String, app.GithubRepo.String)] = true
		}
		added, known := 0, 0
		for _, app := range plan.apps {
			key := identity(app.source, orStr(app.image, ""), orStr(app.repo, ""))
			if have[key] {
				known++
				continue
			}
			have[key] = true
			_, err := db.CreateTrackedApp(r.Context(), database, userID, app.name, app.image, app.repo, app.source, nil, app.version, nil)
			switch {
			case err == nil:
				added++
			case errors.Is(err, db.ErrTrackedAppExists):
				known++
			default:
				fail(err)
				return
			}
		}
		slog.Info("settings imported", "userID", userID, "apps", added)
		runnerOK(w, http.StatusOK, map[string]any{
			"appsAdded": added, "appsKnown": known,
			"sourcesLeftOut": plan.sources, "webhooksLeftOut": plan.webhooks,
		})
	}
}

type importedApp struct {
	name, source         string
	image, repo, version *string
}

type importedJob struct {
	name    string
	enabled bool
	minutes int
}

type configFile struct {
	refreshingToggles *bool
	jobs              []importedJob
	apps              []importedApp
	sources, webhooks int
}

var importableJobs = map[string]bool{"docker-hub-pull": true, "tracked-apps-check": true, "app-version-scan": true}

// readConfigFile checks the whole file before anything is written.
func readConfigFile(file map[string]any) (*configFile, error) {
	general, hasGeneral := file["generalSettings"].(map[string]any)
	apps, hasApps := file["trackedApps"].([]any)
	if !hasGeneral && !hasApps {
		return nil, errors.New("This is not a settings file from Docked.")
	}
	if len(apps) > maxImportedApps {
		return nil, fmt.Errorf("The file has more than %d repos.", maxImportedApps)
	}
	plan := &configFile{
		sources:  len(credArray(file["portainerInstances"])),
		webhooks: len(credArray(file["discordWebhooks"])),
	}
	if on, ok := general["refreshingTogglesEnabled"].(bool); ok {
		plan.refreshingToggles = &on
	}
	jobs, _ := general["batchConfig"].(map[string]any)
	for name, raw := range jobs {
		job, _ := raw.(map[string]any)
		minutes, _ := job["intervalMinutes"].(float64)
		enabled, _ := job["enabled"].(bool)
		if !importableJobs[name] {
			continue // from another release
		}
		if minutes < 1 || minutes > 365*24*60 {
			return nil, fmt.Errorf("The file has no usable interval for %s.", name)
		}
		plan.jobs = append(plan.jobs, importedJob{name, enabled, int(minutes)})
	}
	for i, raw := range apps {
		app, _ := raw.(map[string]any)
		text := func(key string) *string {
			s, _ := app[key].(string)
			if s = strings.TrimSpace(s); s == "" {
				return nil
			}
			return &s
		}
		in := importedApp{source: "docker", image: text("image_name"), repo: text("github_repo"), version: text("current_version")}
		if name := text("name"); name != nil {
			in.name = *name
		}
		if source := text("source_type"); source != nil {
			in.source = *source
		}
		valid := in.name != "" && (in.source == "docker" && in.image != nil || (in.source == "github" || in.source == "gitlab") && in.repo != nil)
		for _, s := range []*string{&in.name, in.image, in.repo, in.version} {
			valid = valid && (s == nil || len(*s) <= 500)
		}
		if !valid {
			return nil, fmt.Errorf("Repo %d in the file is not complete.", i+1)
		}
		plan.apps = append(plan.apps, in)
	}
	return plan, nil
}
