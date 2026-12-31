// Package buildinfo holds the released version of the running server. Every
// place that shows or logs a version reads it from here.
package buildinfo

import (
	"encoding/json"
	"os"
	"strings"
)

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
// local build. APP_VERSION, and a package.json named by PACKAGE_JSON, are
// settings from earlier releases and still win over the built-in number.
func Version() string {
	if v := clean(os.Getenv("APP_VERSION")); v != "" {
		return v
	}
	if path := os.Getenv("PACKAGE_JSON"); path != "" {
		var pkg struct {
			Version string `json:"version"`
		}
		if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &pkg) == nil {
			if v := clean(pkg.Version); v != "" {
				return v
			}
		}
	}
	if v := clean(version); v != "" {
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

func clean(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}
