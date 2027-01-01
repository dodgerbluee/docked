package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The installer has to ask for the names dockhand's releases use.
func TestInstallScriptAsksForAPublishedBinary(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	script, err := GenerateInstallScript(InstallScriptParams{
		Token: strings.Repeat("a1", 32), DockedURL: "http://docked.example.com:3001", DockhandVersion: "1.2.3", Port: 7777})
	if err != nil {
		t.Fatal(err)
	}
	start, end := strings.Index(script, "# Detect architecture"), strings.Index(script, `echo "==> Downloading`)
	if start < 0 || end < start {
		t.Fatal("the script has no architecture step")
	}
	part := "set -eu\nDOCKHAND_VERSION=1.2.3\n" + script[start:end] + "\necho \"$DOWNLOAD_URL\"\n"
	for machine, want := range map[string]string{"x86_64": "amd64", "aarch64": "arm64", "armv7l": "armv7"} {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "uname"), []byte("#!/bin/sh\necho "+machine+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bash, "-c", part)
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "/v1.2.3/dockhand-linux-"+want) {
			t.Errorf("%s asks for %s (%v), want dockhand-linux-%s", machine, out, err, want)
		}
	}
}
