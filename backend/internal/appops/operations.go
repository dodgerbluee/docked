package appops

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/runner"
)

type Target struct {
	BeforeStart func(map[string]any) bool `json:"-"`
	RunnerID    int64                     `json:"runnerId"`
	App         string                    `json:"app"`
	Operation   string                    `json:"operation"`
	Command     string                    `json:"command"`
}

func runnerList(raw map[string]any, key string) []any { items, _ := raw[key].([]any); return items }

func actionWords(s string) string {
	s = strings.NewReplacer("-", " ", "_", " ").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}

// Only whole action names and exact app-qualified variants are aliases.
// Never infer a bulk action from a substring or from shell commands.
func Action(app string, op map[string]any) string {
	if explicit, ok := op["bulkAction"]; ok {
		value, _ := explicit.(string)
		switch actionWords(value) {
		case "upgrade", "restart", "backup":
			return actionWords(value)
		}
		return ""
	}
	app = actionWords(app)
	result := ""
	for _, key := range []string{"name", "label"} {
		text, _ := op[key].(string)
		value := actionWords(text)
		if app != "" {
			if strings.HasSuffix(value, " "+app) {
				value = strings.TrimSuffix(value, " "+app)
			} else {
				value = strings.TrimPrefix(value, app+" ")
			}
		}
		switch value {
		case "upgrade", "update", "install update", "install updates", "system upgrade", "system update":
			value = "upgrade"
		case "restart", "backup":
		case "back up":
			value = "backup"
		default:
			continue
		}
		if result != "" && result != value {
			return ""
		}
		result = value
	}
	return result
}

// Actions resolves all of an app's operations together, by index. Package hosts
// commonly pair "update" (refresh the index) with "upgrade" (install), so a bare
// "update" is only the upgrade action when the app has no actual upgrade.
func Actions(app string, ops []any) []string {
	result := make([]string, len(ops))
	refresh := make([]bool, len(ops))
	hasUpgrade := false
	for i, raw := range ops {
		op, _ := raw.(map[string]any)
		result[i] = Action(app, op)
		if result[i] != "upgrade" {
			continue
		}
		if _, explicit := op["bulkAction"]; !explicit {
			name, _ := op["name"].(string)
			value := actionWords(name)
			refresh[i] = value == "update" || value == "system update"
		}
		hasUpgrade = hasUpgrade || !refresh[i]
	}
	for i := range result {
		if hasUpgrade && refresh[i] {
			result[i] = ""
		}
	}
	return result
}

func Annotate(apps []any) {
	for _, raw := range apps {
		app, _ := raw.(map[string]any)
		name, _ := app["name"].(string)
		ops := runnerList(app, "operations")
		actions := Actions(name, ops)
		for i, item := range ops {
			if op, ok := item.(map[string]any); ok && op != nil {
				op["bulkAction"] = actions[i]
			}
		}
	}
}

func matchesAppAction(apps []any, target Target, action string) bool {
	matches := 0
	var found map[string]any
	for _, raw := range apps {
		app, _ := raw.(map[string]any)
		if app["name"] != target.App {
			continue
		}
		if found != nil {
			return false
		}
		found = app
		ops := runnerList(app, "operations")
		actions := Actions(target.App, ops)
		for i, item := range ops {
			op, _ := item.(map[string]any)
			if op["active"] == true {
				return false
			}
			if actions[i] != action {
				if op["name"] == target.Operation {
					return false
				}
				continue
			}
			command, _ := op["command"].(string)
			if op["name"] != target.Operation || command != target.Command {
				return false
			}
			matches++
		}
	}
	return matches == 1 && (target.BeforeStart == nil || target.BeforeStart(found))
}

func ValidSegment(s string) bool {
	return strings.TrimSpace(s) != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\\x00")
}

func Run(ctx context.Context, database *sql.DB, uid int64, target Target, action string, emit func(string, string)) {
	rr, err := db.GetRunnerByID(ctx, database, target.RunnerID, uid)
	if err != nil || rr == nil || !rr.Enabled {
		emit("rejected", "Runner unavailable")
		return
	}
	live, err := runner.FetchJSON(ctx, *rr, "/apps", nil)
	if err != nil {
		emit("rejected", "Unable to verify the current app on the runner")
		return
	}
	if !matchesAppAction(runnerList(live, "apps"), target, action) {
		emit("rejected", "App is busy or the reviewed operation changed. Refresh and review again.")
		return
	}
	emit("started", "")
	path := "/apps/" + url.PathEscape(target.App) + "/operations/" + url.PathEscape(target.Operation) + "/run"
	resp, err := runner.OpenSSEStream(ctx, *rr, http.MethodPost, path)
	if err != nil {
		var status *runner.HTTPError
		if errors.As(err, &status) {
			emit("rejected", status.Error())
		} else {
			emit("disconnected", "")
		}
		return
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 2<<20)
	var event string
	var data []string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if event == "log" || event == "done" || event == "error" {
				emit(event, strings.Join(data, "\n"))
				if event == "done" {
					return
				}
			}
			event = ""
			data = nil
		} else if field, value, ok := strings.Cut(line, ":"); ok {
			switch field {
			case "event":
				event = strings.TrimSpace(value)
			case "data":
				data = append(data, strings.TrimPrefix(value, " "))
			}
		}
	}
	// Only a real done event proves completion. The task dock reconciles
	// interrupted streams against the runner's persisted lastRun.
	emit("disconnected", "")
}
