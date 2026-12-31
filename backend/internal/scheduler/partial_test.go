package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/imagesync"
)

// One powered-off host must not turn the configured interval into a full-fleet
// rescan on every scheduler tick.
func TestPartialScanKeepsConfiguredInterval(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(filepath.Join(t.TempDir(), "partial.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"containers":[],"apps":[]}`))
	}))
	t.Cleanup(up.Close)
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	for name, url := range map[string]string{"up": up.URL, "down": down.URL} {
		if _, err := database.Exec(`INSERT INTO runners (user_id,name,url,api_key,enabled,docker_enabled) VALUES (1,?,?,'k',1,1)`, name, url); err != nil {
			t.Fatal(err)
		}
	}
	s := New(imagesync.NewService(database, nil))
	for _, job := range []string{imagesync.JobType, imagesync.AppVersionJobType} {
		s.runJob(ctx, 1, job, 720, job)
		if age := time.Since(s.lastRun[job]); age > time.Minute {
			t.Errorf("%s: partial scan rescheduled as if it last ran %v ago", job, age)
		}
	}
}
