package intents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dockedapp/backend/internal/appops"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/runner"
	"golang.org/x/mod/semver"
)

// AppRef is the durable identity used by the runner's named operation API.
type AppRef struct {
	RunnerID int64  `json:"runnerId"`
	Name     string `json:"name"`
}
type AppPolicy struct {
	Action      string   `json:"action"`
	Scope       string   `json:"scope"`
	RunnerIDs   []int64  `json:"runnerIds"`
	Apps        []AppRef `json:"apps"`
	Exclude     []AppRef `json:"exclude"`
	UpdatesOnly bool     `json:"updatesOnly"`
}

func ParseAppPolicy(raw string) (AppPolicy, error) {
	var p AppPolicy
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || decoder.Decode(&p) != nil || !slices.Contains([]string{"upgrade", "restart", "backup"}, p.Action) || (p.Action == "upgrade" && !p.UpdatesOnly) {
		return p, errors.New("choose a valid app action; upgrades require pending updates")
	}
	if (p.Scope != "all" && p.Scope != "selected") || len(p.RunnerIDs) == 0 || (p.Scope == "selected" && (len(p.Apps) == 0 || len(p.Exclude) > 0)) || (p.Scope == "all" && len(p.Apps) > 0) {
		return p, errors.New("select runners and a valid app scope")
	}
	seen := map[int64]bool{}
	for _, id := range p.RunnerIDs {
		if id <= 0 || seen[id] {
			return p, errors.New("invalid or duplicate runner")
		}
		seen[id] = true
	}
	refs := map[AppRef]bool{}
	for _, a := range slices.Concat(p.Apps, p.Exclude) {
		if !seen[a.RunnerID] || !appops.ValidSegment(a.Name) || refs[a] {
			return p, errors.New("invalid or duplicate app selection")
		}
		refs[a] = true
	}
	return p, nil
}

func (p AppPolicy) ValidateSchedule(kind, cron string) error {
	if kind == "immediate" {
		if p.Action != "upgrade" {
			return errors.New("only upgrades can run on a new app update")
		}
		return nil
	}
	if _, err := parseCron(cron); kind != "scheduled" || err != nil || len(strings.Fields(cron)) != 5 {
		return errors.New("enter a valid five-field cron schedule")
	}
	return nil
}

type AppResult struct {
	AppRef
	Runner    string `json:"runner"`
	Operation string `json:"operation,omitempty"`
	Label     string `json:"label,omitempty"`
	Version   string `json:"version,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	command   string
}
type AppReport struct {
	Action string      `json:"action"`
	DryRun bool        `json:"dryRun"`
	Items  []AppResult `json:"items"`
}

var numericVersion = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)*)(.*)$`)

// Match Apps' comparison: compare every numeric component before suffixes.
// A runner reporting an older release must never trigger a downgrade.
func newer(current, latest string) bool {
	clean := func(v string) string { return strings.TrimLeft(strings.TrimSpace(v), "vV") }
	a, b := clean(current), clean(latest)
	if a == "" || b == "" || a == b {
		return false
	}
	x, y := numericVersion.FindStringSubmatch(a), numericVersion.FindStringSubmatch(b)
	if x == nil || y == nil {
		return true
	}
	left, right := strings.Split(x[1], "."), strings.Split(y[1], ".")
	part := func(xs []string, i int) uint64 {
		if i >= len(xs) {
			return 0
		}
		n, _ := strconv.ParseUint(xs[i], 10, 64)
		return n
	}
	for i := 0; i < max(len(left), len(right)); i++ {
		if v, w := part(left, i), part(right, i); v != w {
			return w > v
		}
	}
	pre, post := "v0.0.0"+x[2], "v0.0.0"+y[2]
	if semver.IsValid(pre) && semver.IsValid(post) {
		return semver.Compare(post, pre) > 0
	}
	return a != b
}

func updateVersion(ctx context.Context, app map[string]any) string {
	current, _ := app["currentVersion"].(string)
	latest, _ := app["latestVersion"].(string)
	source, _ := app["versionSource"].(map[string]any)
	if repo, _ := source["repo"].(string); source["type"] == "github" && repo != "" {
		latest, _ = runner.LatestReleaseTag(ctx, repo, false)
	}
	if newer(current, latest) {
		return latest
	}
	if app["systemUpdatesAvailable"] == true {
		return fmt.Sprintf("packages:%v:%v", app["systemUpdateCount"], current)
	}
	return ""
}

func (p AppPolicy) resolve(ctx context.Context, host db.RunnerRow, app map[string]any) AppResult {
	name, _ := app["name"].(string)
	item := AppResult{AppRef: AppRef{host.ID, name}, Runner: host.Name, Status: "skipped"}
	if slices.Contains(p.Exclude, item.AppRef) {
		item.Reason = "Excluded"
		return item
	}
	ops, _ := app["operations"].([]any)
	count := 0
	for _, raw := range ops {
		op, _ := raw.(map[string]any)
		if op["active"] == true {
			item.Reason = "Already running"
			return item
		}
		if appops.Action(name, op) != p.Action {
			continue
		}
		count++
		item.Operation, _ = op["name"].(string)
		item.Label, _ = op["label"].(string)
		item.command, _ = op["command"].(string)
	}
	if count == 0 {
		item.Reason = "No " + p.Action + " action"
		return item
	}
	if count > 1 {
		item.Reason = "Multiple " + p.Action + " actions"
		return item
	}
	if !appops.ValidSegment(item.Operation) || !appops.ValidSegment(name) {
		item.Reason = "Invalid operation or app name"
		return item
	}
	if p.UpdatesOnly {
		item.Version = updateVersion(ctx, app)
		if item.Version == "" {
			item.Reason = "No pending update"
			return item
		}
	}
	item.Status = "eligible"
	return item
}

// PreviewApps is also the execution planner. Scope never falls back to all
// runners or to container matching when a runner disappears.
func PreviewApps(ctx context.Context, database *sql.DB, uid int64, p AppPolicy) (AppReport, error) {
	result := AppReport{Action: p.Action, DryRun: true, Items: []AppResult{}}
	for _, rid := range p.RunnerIDs {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		host, err := db.GetRunnerByID(ctx, database, rid, uid)
		if err != nil {
			return result, err
		}
		missing := AppResult{AppRef: AppRef{RunnerID: rid}, Runner: fmt.Sprintf("Runner %d", rid), Status: "failed", Reason: "Runner unavailable"}
		if host == nil || !host.Enabled {
			result.Items = append(result.Items, missing)
			continue
		}
		missing.Runner = host.Name
		raw, err := runner.FetchJSON(ctx, *host, "/apps", nil)
		items, ok := raw["apps"].([]any)
		if err != nil || !ok {
			result.Items = append(result.Items, missing)
			continue
		}
		seen := map[string]int{}
		for _, raw := range items {
			app, _ := raw.(map[string]any)
			name, _ := app["name"].(string)
			if p.Scope == "selected" && !slices.Contains(p.Apps, AppRef{rid, name}) {
				continue
			}
			if i, duplicate := seen[name]; duplicate {
				result.Items[i].Status = "skipped"
				result.Items[i].Reason = "Ambiguous app name"
				continue
			}
			seen[name] = len(result.Items)
			result.Items = append(result.Items, p.resolve(ctx, *host, app))
		}
		for _, ref := range p.Apps {
			if _, ok := seen[ref.Name]; ref.RunnerID == rid && !ok {
				result.Items = append(result.Items, AppResult{AppRef: ref, Runner: host.Name, Status: "skipped", Reason: "App not found"})
			}
		}
	}
	return result, nil
}

func (e *Executor) executeApps(ctx context.Context, intent *db.IntentRow, uid, id int64, trigger string, dry bool, opts ExecOptions, start time.Time) (*Summary, error) {
	p, err := ParseAppPolicy(intent.AppPolicy.String)
	if err != nil {
		return nil, err
	}
	if err = p.ValidateSchedule(intent.ScheduleType, intent.ScheduleCron.String); err != nil {
		return nil, err
	}
	report, err := PreviewApps(ctx, e.DB, uid, p)
	if err != nil {
		return nil, err
	}
	report.DryRun = dry
	save := func(c context.Context) error {
		data, err := json.Marshal(report)
		if err != nil {
			return err
		}
		_, err = e.DB.ExecContext(c, "UPDATE intent_executions SET app_report=? WHERE id=? AND user_id=?", string(data), id, uid)
		return err
	}
	if err = save(ctx); err != nil {
		return nil, err
	}
	failed, success := 0, 0
	for i := range report.Items {
		item := &report.Items[i]
		if item.Status == "eligible" {
			e.runApp(ctx, intent, uid, trigger, dry, p, item)
		}
		switch item.Status {
		case "failed":
			failed++
		case "completed", "dry_run":
			success++
		}
	}
	done, cancel := terminalCtx(ctx)
	defer cancel()
	if err = save(done); err != nil {
		return nil, err
	}
	status := "completed"
	if failed > 0 {
		status = "failed"
		if success > 0 {
			status = "partial"
		}
	}
	if err = db.UpdateIntentExecution(done, e.DB, id, status, 0, 0, 0, 0, nil); err != nil {
		return nil, err
	}
	if trigger != "manual" {
		e.updateLastEvaluated(done, intent, uid, id, opts.TriggerTime)
	} else {
		// Manual runs update history without moving the scheduled trigger.
		if _, err = e.DB.ExecContext(done, "UPDATE intents SET last_execution_id=? WHERE id=? AND user_id=?", id, intent.ID, uid); err != nil {
			return nil, err
		}
	}
	e.publish(done, uid, id)
	return &Summary{ExecutionID: id, IntentName: intent.Name, TriggerType: trigger, Status: status, DurationMs: time.Since(start).Milliseconds()}, nil
}

func (e *Executor) runApp(ctx context.Context, intent *db.IntentRow, uid int64, trigger string, dry bool, p AppPolicy, item *AppResult) {
	item.Status = "skipped"
	// Claim the version only after acquiring the lock and rechecking the live
	// operation. A busy runner must remain eligible on the next scan.
	claim := func() bool {
		item.Status = "skipped"
		current, err := db.GetIntentByID(ctx, e.DB, intent.ID, uid)
		if err != nil || current == nil || current.AppPolicy != intent.AppPolicy || current.DryRun != intent.DryRun || current.ScheduleType != intent.ScheduleType || current.ScheduleCron != intent.ScheduleCron || current.ScheduleTimezone != intent.ScheduleTimezone || (trigger != "manual" && current.Enabled != 1) {
			item.Reason = "Intent changed or unavailable"
			return false
		}
		if trigger == "scan_detected" {
			result, err := e.DB.ExecContext(ctx, `INSERT INTO intent_app_versions(intent_id,runner_id,app,dry_run,version) VALUES(?,?,?,?,?)
 ON CONFLICT(intent_id,runner_id,app,dry_run) DO UPDATE SET version=excluded.version WHERE version<>excluded.version`, intent.ID, item.RunnerID, item.Name, dry, item.Version)
			if err != nil {
				item.Status = "failed"
				item.Reason = "Could not record update version"
				return false
			}
			if n, err := result.RowsAffected(); err != nil || n == 0 {
				item.Reason = "Version already processed"
				return false
			}
		}
		return true
	}
	if dry && !claim() {
		return
	}
	if dry {
		item.Status = "dry_run"
		return
	}
	key, owner := fmt.Sprintf("app:%d:%s", item.RunnerID, item.Name), "intent:"+randHexToken()
	locked, err := db.AcquireUpgradeLock(ctx, e.DB, key, owner)
	if err != nil {
		item.Status = "failed"
		item.Reason = "Could not acquire app lock"
		return
	}
	if !locked {
		item.Reason = "Another intent is running"
		return
	}
	defer func() {
		done, cancel := terminalCtx(ctx)
		defer cancel()
		db.ReleaseUpgradeLock(done, e.DB, key, owner)
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if db.RefreshUpgradeLock(ctx, e.DB, key, owner) != nil {
					cancel()
					return
				}
			}
		}
	}()
	target := appops.Target{RunnerID: item.RunnerID, App: item.Name, Operation: item.Operation, Command: item.command, BeforeStart: func(app map[string]any) bool {
		if p.UpdatesOnly && updateVersion(ctx, app) != item.Version {
			return false
		}
		if !claim() {
			return false
		}
		item.Status = "failed"
		return true
	}}
	item.Status = "failed"
	item.Reason = ""
	appops.Run(ctx, e.DB, uid, target, p.Action, func(event, data string) {
		switch event {
		case "started":
			item.Reason = "Runner did not confirm completion"
		case "rejected":
			if item.Reason == "" {
				item.Reason = "Runner rejected the operation or the app changed"
			}
		case "done":
			var result struct {
				ExitCode *int `json:"exitCode"`
			}
			if json.Unmarshal([]byte(data), &result) == nil && result.ExitCode != nil {
				if *result.ExitCode == 0 {
					item.Status = "completed"
					item.Reason = ""
				} else {
					item.Reason = fmt.Sprintf("Exit code %d", *result.ExitCode)
				}
			}
		}
	})
}
