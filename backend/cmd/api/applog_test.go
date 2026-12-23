package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppLogRotation(t *testing.T) {
	dir := t.TempDir()
	file, err := openAppLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	logger := slog.New(slog.NewJSONHandler(file, nil))
	logger.Info("first")
	file.size = maxLogBytes
	logger.Info("second")
	for name, want := range map[string]string{"combined.log": "second", "combined.log.1": "first"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(b), want) || strings.Count(string(b), "\n") != 1 {
			t.Fatalf("%s: %s %v", name, b, err)
		}
	}
}
