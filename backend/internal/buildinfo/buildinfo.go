// Package buildinfo holds the released version of the running server. Every
// place that shows or logs a version reads it from here.
package buildinfo

import "strings"

// version is set at build time from the image's VERSION build argument:
//
//	go build -ldflags "-X github.com/dockedapp/backend/internal/buildinfo.version=1.2.3"
var version = "dev"

// Info is what the version endpoints report.
type Info struct {
	Version     string
	Environment string
	// IsDevBuild is true for a build that is not a published release.
	IsDevBuild bool
}

// Version returns the release number without a leading "v", or "dev" for a
// local build. Nothing outside the build can change it.
func Version() string {
	if v := strings.TrimPrefix(strings.TrimSpace(version), "v"); v != "" {
		return v
	}
	return "dev"
}

// Current describes the running build for the given NODE_ENV.
func Current(environment string) Info {
	if environment == "" {
		environment = "development"
	}
	v := Version()
	unreleased := v == "dev" || v == "1.0.0"
	releaseRunLocally := environment != "production" && !strings.Contains(v, "-dev")
	return Info{Version: v, Environment: environment, IsDevBuild: unreleased || releaseRunLocally}
}

// SetForTest replaces the built version and returns how to put it back.
func SetForTest(v string) (restore func()) {
	old := version
	version = v
	return func() { version = old }
}
