package handlers

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/runner"
)

type appTarget struct {
	RunnerID  int64  `json:"runnerId"`
	App       string `json:"app"`
	Operation string `json:"operation"`
	Command   string `json:"command"`
}

type appEvent struct {
	Index int    `json:"index"`
	Event string `json:"event"`
	Data  string `json:"data"`
}

func actionWords(s string) string {
	s = strings.NewReplacer("-", " ", "_", " ").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}

// Only whole action names and exact app-qualified variants are aliases.
// Never infer a bulk action from a substring or from shell commands.
func operationAction(app string, op map[string]any) string {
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

func annotateAppActions(apps []any) {
	for _, raw := range apps {
		app, _ := raw.(map[string]any)
		name, _ := app["name"].(string)
		for _, item := range runnerList(app, "operations") {
			if op, ok := item.(map[string]any); ok && op != nil {
				op["bulkAction"] = operationAction(name, op)
			}
		}
	}
}

func matchesAppAction(apps []any, target appTarget, action string) bool {
	matches := 0
	for _, raw := range apps {
		app, _ := raw.(map[string]any)
		if app["name"] != target.App {
			continue
		}
		for _, item := range runnerList(app, "operations") {
			op, _ := item.(map[string]any)
			if op["active"] == true {
				return false
			}
			if operationAction(target.App, op) != action {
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
	return matches == 1
}

// RunAppBatch uses one authenticated, rate-limited request. Each line carries
// the original selection index so interleaved logs stay with the right task.
func RunAppBatch(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid := auth.UserIDFromContext(r.Context())
		if uid == 0 {
			runnerFail(w, 401, "Authentication required")
			return
		}
		var req struct {
			Action  string      `json:"action"`
			Targets []appTarget `json:"targets"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || len(req.Targets) == 0 || len(req.Targets) > 500 ||
			(req.Action != "upgrade" && req.Action != "restart" && req.Action != "backup") {
			runnerFail(w, 400, "Invalid bulk action or selection (1–500 apps)")
			return
		}
		type identity struct {
			runner int64
			app    string
		}
		seen := map[identity]bool{}
		for _, target := range req.Targets {
			key := identity{target.RunnerID, target.App}
			if seen[key] || target.RunnerID <= 0 || !validAppSegment(target.App) || !validAppSegment(target.Operation) {
				runnerFail(w, 400, "Invalid or duplicate app")
				return
			}
			seen[key] = true
		}

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Time{})
		_ = rc.Flush()
		encoder := json.NewEncoder(w)
		var mu sync.Mutex
		emit := func(e appEvent) {
			mu.Lock()
			defer mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			if encoder.Encode(e) != nil || rc.Flush() != nil {
				cancel()
			}
		}
		// Bound open runner streams even on large installations.
		var workers sync.WaitGroup
		jobs := make(chan int)
		for range min(4, len(req.Targets)) {
			workers.Go(func() {
				for i := range jobs {
					runBatchTarget(ctx, database, uid, req.Targets[i], req.Action, func(event, data string) { emit(appEvent{i, event, data}) })
				}
			})
		}
		for i := range req.Targets {
			select {
			case jobs <- i:
			case <-ctx.Done():
				close(jobs)
				workers.Wait()
				return
			}
		}
		close(jobs)
		workers.Wait()
	}
}

func validAppSegment(s string) bool {
	return strings.TrimSpace(s) != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\\x00")
}

func runBatchTarget(ctx context.Context, database *sql.DB, uid int64, target appTarget, action string, emit func(string, string)) {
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
