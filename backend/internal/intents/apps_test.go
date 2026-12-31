package intents

import (
	"context"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/runner"
	"testing"
)

func TestAppPolicyScopeAndAction(t *testing.T) {
	for _, input := range []string{
		`{"action":"upgrade","runnerIds":[1],"scope":"all"}`,
		`{"action":"restart","runnerIds":[1],"scope":"selected","apps":[]}`,
		`{"action":"backup","runnerIds":[1],"scope":"selected","apps":[{"runnerId":2,"name":"A"}]}`,
		`{"action":"restart","scope":"all","runnerIds":[1],"command":"restart"}`,
	} {
		if _, err := ParseAppPolicy(input); err == nil {
			t.Errorf("accepted invalid scope or action %s", input)
		}
	}
	for _, action := range []string{"backup", "restart"} {
		p := AppPolicy{Action: action, Scope: "all", RunnerIDs: []int64{1, 2}, Exclude: []AppRef{{RunnerID: 2, Name: "A"}}}
		if p.ValidateSchedule("immediate", "") == nil || p.ValidateSchedule("scheduled", "* * * *") == nil || p.ValidateSchedule("scheduled", "0 3 * * *") != nil {
			t.Fatal("invalid schedule handling")
		}
		app := map[string]any{"name": "A", "operations": []any{map[string]any{"name": "custom", "bulkAction": action}}}
		for id, status := range map[int64]string{1: "eligible", 2: "skipped"} {
			item := p.resolve(context.Background(), db.RunnerRow{ID: id}, app)
			if item.Status != status {
				t.Fatalf("%+v", item)
			}
		}
	}
}

func TestAppIntentUpdateComparison(t *testing.T) {
	for _, test := range []struct {
		current, latest string
		want            bool
	}{
		{"v1.2.0", "1.2", false}, {"1.2.3.2", "1.2.3.1", false}, {"1.2.3", "1.2.3-rc.2", false}, {"1.2.3-rc.1", "1.2.3", true}, {"1.9", "1.10", true}, {"", "2", false},
	} {
		if runner.NewerVersion(test.current, test.latest) != test.want {
			t.Errorf("%+v", test)
		}
	}
}
