package imagesync

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/intents"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

type scanTransport func(*http.Request) (*http.Response, error)

func (f scanTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestManualUpgradeBetweenScans(t *testing.T) {
	const repo = "example/web"
	const image = repo + ":latest"
	var running, latest atomic.Value
	var requests atomic.Int32
	transport := remote.DefaultTransport
	t.Cleanup(func() { remote.DefaultTransport = transport })
	remote.DefaultTransport = scanTransport(func(r *http.Request) (*http.Response, error) {
		resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}
		if r.URL.Path == "/v2/" {
			return resp, nil
		}
		if r.Method != "HEAD" || r.URL.Path != "/v2/example/web/manifests/latest" {
			t.Errorf("unexpected registry request %s %s", r.Method, r.URL.Path)
		}
		requests.Add(1)
		resp.Header.Set("Content-Type", "application/vnd.oci.image.index.v1+json")
		resp.ContentLength = 100
		resp.Header.Set("Docker-Content-Digest", latest.Load().(string))
		return resp, nil
	})
	s, database, rr := newScanFixture(t, func(w http.ResponseWriter, r *http.Request) {
		d := running.Load().(string)
		extra := map[string]any{"repoDigests": []string{repo + "@" + d}}
		list := []map[string]any{listEntry("web-"+d, "web", image, extra), listEntry("worker-"+d, "worker", image, extra)}
		runnerHandler(list, nil)(w, r)
	})
	checkIntent := func(want int) {
		t.Helper()
		result, err := intents.FindMatchingContainers(context.Background(), database, &db.IntentRow{UserID: 1}, 1, true, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Matched) != want {
			t.Fatalf("intent found %d upgrade targets, want %d", len(result.Matched), want)
		}
	}
	for i, step := range []struct {
		running, latest string
		updates         int
	}{
		{"a", "a", 0},
		{"b", "b", 0}, // manually pulled and recreated before Docked saw the new tag
		{"b", "c", 2}, // genuinely newer image
		{"c", "c", 0},
	} {
		running.Store("sha256:" + strings.Repeat(step.running, 64))
		latest.Store("sha256:" + strings.Repeat(step.latest, 64))
		if i == 1 {
			checkIntent(0)
		}
		checked, updates, err := s.ScanRunnerContainers(context.Background(), rr, 1)
		if err != nil || checked != 2 || updates != step.updates || requests.Load() != int32(i+1) {
			t.Fatalf("scan %d: checked=%d updates=%d requests=%d error=%v", i, checked, updates, requests.Load(), err)
		}
		checkIntent(step.updates)
	}
}
