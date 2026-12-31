package runner

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// releaseStub serves release lookups and counts them. limited switches it to
// GitHub's exhausted-quota answer.
func releaseStub(t *testing.T) (hits *atomic.Int32, limited *atomic.Bool) {
	t.Helper()
	hits, limited = new(atomic.Int32), new(atomic.Bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if limited.Load() {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(30*time.Minute).Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"tag_name":"v2.0.0"}`)
	}))
	prev, prevTTL := GitHubAPIBase, releaseTTL
	GitHubAPIBase = srv.URL
	ClearReleaseCache()
	t.Cleanup(func() {
		srv.Close()
		GitHubAPIBase, releaseTTL = prev, prevTTL
		ClearReleaseCache()
	})
	return hits, limited
}

// A known release does not stop existing because GitHub throttled the refresh.
func TestLatestReleaseSurvivesFailedRefresh(t *testing.T) {
	_, limited := releaseStub(t)
	releaseTTL = 10 * time.Millisecond
	if tag, ok := LatestReleaseTag(context.Background(), "o/app", false); !ok || tag != "v2.0.0" {
		t.Fatalf("first lookup = %q %v", tag, ok)
	}
	time.Sleep(20 * time.Millisecond)
	limited.Store(true)
	for range 2 {
		if tag, ok := LatestReleaseTag(context.Background(), "o/app", false); !ok || tag != "v2.0.0" {
			t.Fatalf("known update vanished on a failed refresh: %q %v", tag, ok)
		}
	}
}

// An exhausted quota applies to every repository, so one refusal must stop the
// rest instead of spending a request per app on every page load.
func TestExhaustedQuotaStopsLookups(t *testing.T) {
	hits, limited := releaseStub(t)
	limited.Store(true)
	for i := range 10 {
		if _, ok := LatestReleaseTag(context.Background(), fmt.Sprintf("o/app%d", i), false); ok {
			t.Fatal("throttled lookup reported a release")
		}
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("sent %d requests into an exhausted quota, want 1", n)
	}
}

// Some organizations refuse certain tokens even for public repositories. The
// app must still get its version, and the anonymous quota running out during
// such a retry must not pause lookups the token can make.
func TestOrgTokenRejectionRetriesWithoutToken(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "test-token")
	var anonymousLimited atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		withToken := r.Header.Get("Authorization") != ""
		switch {
		case withToken && strings.HasPrefix(r.URL.Path, "/repos/strict/"):
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"message":"The 'strict' organization forbids access via a fine-grained personal access token"}`)
		case !withToken && anonymousLimited.Load():
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		default:
			fmt.Fprint(w, `{"tag_name":"v2.0.0"}`)
		}
	}))
	prev := GitHubAPIBase
	GitHubAPIBase = srv.URL
	ClearReleaseCache()
	t.Cleanup(func() { srv.Close(); GitHubAPIBase = prev; ClearReleaseCache() })

	if tag, ok := LatestReleaseTag(context.Background(), "strict/app", false); !ok || tag != "v2.0.0" {
		t.Fatalf("rejected token hid the release: %q %v", tag, ok)
	}
	anonymousLimited.Store(true)
	if _, ok := LatestReleaseTag(context.Background(), "strict/other", false); ok {
		t.Fatal("throttled retry reported a release")
	}
	if _, ok := LatestReleaseTag(context.Background(), "open/app", false); !ok {
		t.Fatal("anonymous limit paused token lookups")
	}
}
