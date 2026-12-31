package appops

import (
	"slices"
	"testing"
)

func TestActionsPreferUpgradeOverUpdate(t *testing.T) {
	op := func(name string) any { return map[string]any{"name": name, "label": name} }
	for _, test := range []struct {
		name string
		ops  []any
		want []string
	}{
		{"apt host", []any{op("update"), op("list-upgradable"), op("continue-upgrade"), op("upgrade")}, []string{"", "", "", "upgrade"}},
		{"update only", []any{op("update"), op("restart")}, []string{"upgrade", "restart"}},
		{"two installers", []any{op("install-update"), op("upgrade")}, []string{"upgrade", "upgrade"}},
		{"explicit update", []any{map[string]any{"name": "update", "bulkAction": "upgrade"}, op("upgrade")}, []string{"upgrade", "upgrade"}},
	} {
		if got := Actions("ubuntu", test.ops); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}

	apps := []any{map[string]any{"name": "ubuntu", "operations": []any{op("update"), op("upgrade")}}}
	if !matchesAppAction(apps, Target{App: "ubuntu", Operation: "upgrade"}, "upgrade") {
		t.Error("upgrade was rejected")
	}
	if matchesAppAction(apps, Target{App: "ubuntu", Operation: "update"}, "upgrade") {
		t.Error("index refresh was accepted as an upgrade")
	}
	Annotate(apps)
	if !matchesAppAction(apps, Target{App: "ubuntu", Operation: "upgrade"}, "upgrade") {
		t.Error("annotated app was rejected")
	}
}
