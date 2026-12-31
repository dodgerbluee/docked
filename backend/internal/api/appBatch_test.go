package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAppBatchRoute(t *testing.T) {
	env := newTestEnv(t, true)
	var runs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /apps":
			fmt.Fprint(w, `{"apps":[
   {"name":"Sonarr","operations":[{"name":"apply","label":"Update Sonarr","command":"update.sh"}]},
   {"name":"Grafana","operations":[{"name":"upgrade-grafana"}]},
   {"name":"busy","operations":[{"name":"upgrade"},{"name":"backup","active":true}]},
   {"name":"changed","operations":[{"name":"update","command":"changed.sh"}]},
   {"name":"ambiguous","operations":[{"name":"install-update"},{"name":"upgrade"}]},
   {"name":"wrong","operations":[{"name":"check-update"}]},
   {"name":"custom","operations":[{"name":"patch","bulkAction":"Upgrade"}]}
   ]}`)
		case "POST /apps/Sonarr/operations/apply/run", "POST /apps/Grafana/operations/upgrade-grafana/run", "POST /apps/custom/operations/patch/run":
			runs.Add(1)
			fmt.Fprintf(w, "event: log\r\ndata: %s\r\n\r\nevent: done\ndata: {\"exitCode\":0}\n\n", r.URL.Path)
		default:
			t.Errorf("unexpected upstream request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	_, err := env.database.Exec("INSERT INTO runners (id,user_id,name,url,api_key,enabled) VALUES (1,?,'host',?,'key',1)", env.adminID, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	admin := env.token(t, env.adminID, "admin")
	call := func(token, method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, env.ts.URL+"/api/runners/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("status %v, %s, %v", resp.Status, b, err)
		}
		return string(b)
	}
	listing := call(admin, "GET", "1/apps", "", 200)
	if !strings.Contains(listing, `"bulkAction":"upgrade"`) {
		t.Fatal(listing)
	}
	post := func(token, targets string, status int) string {
		return call(token, "POST", "apps/batch", `{"action":"upgrade","targets":[`+targets+`]}`, status)
	}
	first := `{"runnerId":1,"app":"Sonarr","operation":"apply","command":"update.sh"}`
	post(admin, first+","+first, 400)
	if body := post(env.token(t, env.memberID, "member"), first, 200); !strings.Contains(body, "rejected") || runs.Load() != 0 {
		t.Fatal(body)
	}
	body := post(admin, first+`,
 {"runnerId":1,"app":"Grafana","operation":"upgrade-grafana"},
 {"runnerId":1,"app":"busy","operation":"upgrade"},
 {"runnerId":1,"app":"changed","operation":"update","command":"old.sh"},
 {"runnerId":1,"app":"ambiguous","operation":"upgrade"},
 {"runnerId":1,"app":"wrong","operation":"check-update"},
 {"runnerId":1,"app":"custom","operation":"patch"}`, 200)
	events := map[int]string{}
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		var ev struct {
			Index       int
			Event, Data string
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		events[ev.Index] += ev.Event + " "
		if ev.Event == "log" && !strings.Contains(ev.Data, map[int]string{0: "Sonarr", 1: "Grafana", 6: "custom"}[ev.Index]) {
			t.Fatal(line)
		}
	}
	if runs.Load() != 3 {
		t.Fatal(body)
	}
	for i := 0; i < 7; i++ {
		want := "rejected "
		if i == 0 || i == 1 || i == 6 {
			want = "started log done "
		}
		if events[i] != want {
			t.Fatalf("index %d: %s", i, body)
		}
	}
}
