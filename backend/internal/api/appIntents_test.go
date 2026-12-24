package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/intents"
)

func TestAppIntentOnNonDockerRunner(t *testing.T) {
	env := newTestEnv(t, true)
	var runs atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /apps":
			fmt.Fprint(w, `{"apps":[{"name":"A","currentVersion":"1","latestVersion":"2","operations":[{"name":"apply","label":"Update A","command":"private.sh"}]},{"name":"B","currentVersion":"3","latestVersion":"2","operations":[{"name":"upgrade"}]}]}`)
		case "POST /apps/A/operations/apply/run":
			runs.Add(1)
			fmt.Fprint(w, "event: done\ndata: {\"exitCode\":0}\n\n")
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	if _, err := env.database.Exec("CREATE TABLE IF NOT EXISTS upgrade_locks(target_key TEXT PRIMARY KEY, owner TEXT, expires_at DATETIME,created_at DATETIME)"); err != nil {
		t.Fatal(err)
	}
	for i, values := range []string{"1,0,NULL", "1,1,'unavailable'", "0,1,'ok'"} {
		if _, err := env.database.Exec("INSERT INTO runners(id,user_id,name,url,api_key,enabled,docker_enabled,docker_status) VALUES (?,?,?,?,'key',"+values+")", i+1, env.adminID, fmt.Sprint("host", i), server.URL); err != nil {
			t.Fatal(err)
		}
	}
	token := env.token(t, env.adminID, "admin")
	call := func(query, key string, args map[string]any) string {
		t.Helper()
		resp := env.gql(t, token, query, args)
		if len(resp.Errors) > 0 {
			t.Fatal(resp.Errors)
		}
		return string(resp.Data[key])
	}
	call("{unusedImages{id}}", "unusedImages", nil)
	policy := map[string]any{"action": "upgrade", "scope": "all", "updatesOnly": true, "runnerIds": []int{1}}
	preview := call("query($p:JSON!){previewAppIntent(policy:$p)}", "previewAppIntent", map[string]any{"p": policy})
	if !strings.Contains(preview, "eligible") || !strings.Contains(preview, "No pending update") || strings.Contains(preview, "private.sh") {
		t.Fatal(preview)
	}
	create := "mutation($p:JSON!){createIntent(input:{name:\"A\",scheduleType:IMMEDIATE,appPolicy:$p}){id appPolicy dryRun}}"
	args := map[string]any{"p": policy}
	if len(env.gql(t, env.token(t, env.memberID, "member"), create, args).Errors) == 0 {
		t.Fatal("accepted another user's runner")
	}
	saved := call(create, "createIntent", args)
	if !strings.Contains(saved, `"dryRun":true`) {
		t.Fatal(saved)
	}
	dry := call(`mutation{dryRunIntent(id:"1"){appReport status}}`, "dryRunIntent", nil)
	if !strings.Contains(dry, "dry_run") || runs.Load() != 0 {
		t.Fatal(dry)
	}
	call(`mutation{updateIntent(id:"1",input:{dryRun:false}){id}}`, "updateIntent", nil)
	ctx := context.Background()
	row, err := db.GetIntentByID(ctx, env.database, 1, env.adminID)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	executor := intents.Executor{DB: env.database}
	for i := 0; i < 2; i++ {
		result, err := executor.ExecuteIntent(ctx, row, env.adminID, intents.ExecOptions{TriggerType: "scan_detected"})
		if err != nil || result.Status != "completed" {
			t.Fatalf("%+v %v", result, err)
		}
	}
	history := call(`{intentExecutions(intentId:"1"){items{appReport}}}`, "intentExecutions", nil)
	if runs.Load() != 1 || !strings.Contains(history, "Version already processed") || !strings.Contains(history, "completed") {
		t.Fatal(runs.Load(), history)
	}
}

func TestUnavailableDockerStopsImageRequests(t *testing.T) {
	env := newTestEnv(t, true)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		requests.Add(1)
		http.Error(w, `{"error":"Docker is not available on this runner"}`, 503)
	}))
	defer server.Close()
	if _, err := env.database.Exec("INSERT INTO runners(user_id,name,url,api_key,enabled,docker_enabled,docker_status) VALUES (?,'host',?,'key',1,1,'ok')", env.adminID, server.URL); err != nil {
		t.Fatal(err)
	}
	token := env.token(t, env.adminID, "admin")
	for i := 0; i < 3; i++ {
		if i == 2 {
			if _, err := db.UpdateRunnerDockerStatus(context.Background(), env.database, 1, "ok"); err != nil {
				t.Fatal(err)
			}
		}
		resp := env.gql(t, token, "{unusedImages{id}}", nil)
		if len(resp.Errors) > 0 {
			t.Fatal(resp.Errors)
		}
		if requests.Load() != []int32{1, 1, 2}[i] {
			t.Fatalf("step %d: %d requests", i, requests.Load())
		}
	}
}
