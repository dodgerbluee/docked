package registry

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/dockedapp/backend/internal/ghlimit"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Scans repeat these lookups; they must not each cost a GitHub request, and an
// exhausted quota must surface as a rate limit so stored state is kept.
func TestGitHubReleaseLookupsAreCachedAndRespectQuota(t *testing.T) {
	hits, status, body := 0, 200, `{"tag_name":"v1"}`
	prev := http.DefaultClient.Transport
	http.DefaultClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		hits++
		h := http.Header{}
		if status == http.StatusForbidden {
			h.Set("X-RateLimit-Remaining", "0")
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = prev; ghlimit.Reset() })

	p := NewGitHubReleasesProvider()
	ctx := context.Background()
	get := func(url string) error { _, err := p.getRelease(ctx, url); return err }
	for range 3 {
		if err := get("https://api.github.com/a"); err != nil {
			t.Fatal(err)
		}
	}
	status = 404
	for range 3 {
		if get("https://api.github.com/b") == nil {
			t.Fatal("missing release reported as found")
		}
	}
	if hits != 2 {
		t.Fatalf("%d requests for two releases, want 2", hits)
	}
	status = 403
	for range 3 {
		if err := get("https://api.github.com/c"); !IsRateLimitError(err) {
			t.Fatalf("exhausted quota reported as %v", err)
		}
	}
	if hits != 3 {
		t.Fatalf("kept calling into an exhausted quota: %d requests", hits)
	}
	status = 200
	ghlimit.Reset()
	if err := get("https://api.github.com/c"); err != nil {
		t.Fatalf("no recovery after the quota reset: %v", err)
	}
}
