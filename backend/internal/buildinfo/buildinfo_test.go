package buildinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func setBuilt(t *testing.T, v string) {
	t.Helper()
	old := version
	version = v
	t.Cleanup(func() { version = old })
	t.Setenv("APP_VERSION", "")
	t.Setenv("PACKAGE_JSON", "")
}

func TestVersionSources(t *testing.T) {
	setBuilt(t, "v3.32.0")
	if got := Version(); got != "3.32.0" {
		t.Fatalf("built version = %q", got)
	}

	pkg := filepath.Join(t.TempDir(), "package.json")
	if err := os.WriteFile(pkg, []byte(`{"version":"3.31.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PACKAGE_JSON", pkg)
	if got := Version(); got != "3.31.0" {
		t.Fatalf("PACKAGE_JSON version = %q", got)
	}

	t.Setenv("APP_VERSION", "3.30.0")
	if got := Version(); got != "3.30.0" {
		t.Fatalf("APP_VERSION version = %q", got)
	}
}

func TestVersionIsDevWithoutABuildArgument(t *testing.T) {
	for _, v := range []string{"dev", ""} {
		setBuilt(t, v)
		if got := Version(); got != "dev" {
			t.Fatalf("version = %q, want dev", got)
		}
	}
}

func TestIsDevBuild(t *testing.T) {
	cases := []struct {
		version, env string
		want         bool
	}{
		{"3.30.0-dev", "production", false},
		{"3.30.0-dev", "development", false},
		{"1.0.0", "production", true},
		{"3.29.3", "development", true},
		{"3.29.3", "", true},
		{"3.29.3", "production", false},
		{"dev", "production", true},
	}
	for _, tc := range cases {
		setBuilt(t, tc.version)
		if got := Current(tc.env); got.IsDevBuild != tc.want || got.Version != tc.version {
			t.Errorf("Current(%q) with %q = %+v, want dev %v", tc.env, tc.version, got, tc.want)
		}
	}
}
