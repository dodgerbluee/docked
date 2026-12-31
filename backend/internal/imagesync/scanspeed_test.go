package imagesync

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// Every scan now asks the registry about every image, so lookups must overlap,
// and an image that cannot be resolved must be asked about once per scan rather
// than once per container.
func TestScanLooksUpImagesConcurrentlyAndOnce(t *testing.T) {
	// A desktop credential helper runs under a process-wide lock and would
	// serialize the lookups being measured.
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	const images, latency = 24, 40 * time.Millisecond
	var active, peak, missing atomic.Int32
	var mu sync.Mutex
	seen := map[string]int{}
	transport := remote.DefaultTransport
	t.Cleanup(func() { remote.DefaultTransport = transport })
	remote.DefaultTransport = scanTransport(func(r *http.Request) (*http.Response, error) {
		resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}
		if r.URL.Path == "/v2/" {
			return resp, nil
		}
		n := active.Add(1)
		defer active.Add(-1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(latency)
		mu.Lock()
		seen[r.URL.Path]++
		mu.Unlock()
		if strings.Contains(r.URL.Path, "/missing/manifests/") {
			missing.Add(1)
			resp.StatusCode = 404
			return resp, nil
		}
		resp.Header.Set("Content-Type", "application/vnd.oci.image.index.v1+json")
		resp.ContentLength = 100
		resp.Header.Set("Docker-Content-Digest", "sha256:"+strings.Repeat("b", 64))
		return resp, nil
	})
	old := "@sha256:" + strings.Repeat("a", 64)
	var list []map[string]any
	for i := range images {
		repo := fmt.Sprintf("example/app%d", i)
		list = append(list, listEntry(fmt.Sprintf("c%d", i), fmt.Sprintf("app%d", i), repo+":latest",
			map[string]any{"repoDigests": []string{repo + old}}))
	}
	for i := range 4 {
		list = append(list, listEntry(fmt.Sprintf("m%d", i), fmt.Sprintf("m%d", i), "example/missing:latest", nil))
	}
	s, _, rr := newScanFixture(t, runnerHandler(list, nil))
	start := time.Now()
	checked, updated, err := s.ScanRunnerContainers(context.Background(), rr, 1)
	t.Logf("scan took %v, peak concurrency %d", time.Since(start), peak.Load())
	if err != nil || checked != images+4 || updated != images {
		t.Fatalf("checked=%d updated=%d err=%v", checked, updated, err)
	}
	if missing.Load() != 1 {
		t.Errorf("unresolvable image looked up %d times in one scan, want 1", missing.Load())
	}
	for path, n := range seen {
		if n != 1 {
			t.Errorf("%s requested %d times", path, n)
		}
	}
	if p := peak.Load(); p < 2 || p > 8 {
		t.Errorf("peak concurrent lookups = %d, want 2..8", p)
	}
}
