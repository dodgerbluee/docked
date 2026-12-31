package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/dockedapp/backend/internal/ghlimit"
	"golang.org/x/sync/singleflight"
)

// GitHub latest-release lookups for the runner surface (dockhand installer
// version, heartbeat latest_version, operations/apps version enrichment).
// Mirrors Node's githubService.getLatestRelease: 1-hour cache, optional
// GITHUB_TOKEN, skipCache for install-time freshness.

// GitHubAPIBase is the API root used for release lookups. Exported as a var
// so tests can point it at a stub server.
var GitHubAPIBase = "https://api.github.com"

const (
	releaseFetchTimeout = 10 * time.Second
	// releaseRetryDelay spaces out retries for a repository whose lookup failed.
	releaseRetryDelay = 5 * time.Minute
	// releaseLookupWorkers bounds the parallel lookups for one app listing.
	releaseLookupWorkers = 6
)

// cachedRelease keeps the last answer GitHub gave. It outlives releaseTTL on
// purpose: when a refresh fails, the last known release is still a release, and
// dropping it made every pending app update disappear. An empty tag is a
// definitive "this repository has no releases".
type cachedRelease struct {
	tag     string
	fetched time.Time // last definitive answer
	err     error     // why the latest refresh failed, nil when it did not
	retryAt time.Time // no new attempt before this after a failure
}

// Release is the outcome of a latest-release lookup. Err means the latest
// release could not be verified; Tag may still hold the last known one. Both
// empty means the repository has no releases.
type Release struct {
	Tag string
	Err error
}

var (
	releaseCacheMu sync.Mutex
	releaseCache   = map[string]cachedRelease{}
	releaseTTL     = time.Hour
	releaseFlight  singleflight.Group
)

// ReleaseCacheSize reports the live entry count for debug introspection.
func ReleaseCacheSize() int {
	releaseCacheMu.Lock()
	defer releaseCacheMu.Unlock()
	return len(releaseCache)
}

// Cache size bounds: an expired entry used to leave the map only by being
// overwritten, so it grew with every repo the instance had ever looked up.
const (
	releaseCacheSweep = 1024
	releaseCacheMax   = 4096
)

// sweepReleaseCacheLocked drops expired entries, then the entries that expire
// soonest if the map is still over the cap. Caller must hold releaseCacheMu.
func sweepReleaseCacheLocked(now time.Time) {
	for k, e := range releaseCache {
		if now.Sub(e.fetched) >= releaseTTL {
			delete(releaseCache, k)
		}
	}
	if len(releaseCache) <= releaseCacheMax {
		return
	}
	fetched := make([]time.Time, 0, len(releaseCache))
	for _, e := range releaseCache {
		fetched = append(fetched, e.fetched)
	}
	sort.Slice(fetched, func(i, j int) bool { return fetched[i].Before(fetched[j]) })
	cutoff := fetched[len(fetched)-releaseCacheMax]
	for k, e := range releaseCache {
		if !e.fetched.After(cutoff) {
			delete(releaseCache, k)
		}
	}
}

// ClearReleaseCache empties the runner release cache (debug cache-clear).
func ClearReleaseCache() {
	releaseCacheMu.Lock()
	defer releaseCacheMu.Unlock()
	releaseCache = map[string]cachedRelease{}
	ghlimit.Reset()
}

// LatestReleaseTag returns the latest known release tag_name for a GitHub repo
// ("owner/name"). ok=false means no release is known (the caller decides the
// fallback, matching Node's try/catch → "latest" / null semantics). With
// skipCache only a fresh answer counts.
func LatestReleaseTag(ctx context.Context, repo string, skipCache bool) (string, bool) {
	r := lookupRelease(ctx, repo, skipCache)
	if skipCache && r.Err != nil {
		return "", false
	}
	return r.Tag, r.Tag != ""
}

// LatestReleases looks up several repositories in parallel.
func LatestReleases(ctx context.Context, repos []string) map[string]Release {
	out := make(map[string]Release, len(repos))
	for _, repo := range repos {
		out[repo] = Release{}
	}
	unique := make([]string, 0, len(out))
	for repo := range out {
		unique = append(unique, repo)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, releaseLookupWorkers)
	for _, repo := range unique {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			r := lookupRelease(ctx, repo, false)
			mu.Lock()
			out[repo] = r
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func lookupRelease(ctx context.Context, repo string, skipCache bool) Release {
	if repo == "" {
		return Release{}
	}
	if !skipCache {
		if r, ok := usableRelease(repo); ok {
			return r
		}
	}
	key := repo
	if skipCache {
		key += "|fresh"
	}
	// Several runners usually host the same apps and load together. The shared
	// request must not die with whichever browser tab happened to start it.
	ch := releaseFlight.DoChan(key, func() (any, error) {
		if !skipCache {
			if r, ok := usableRelease(repo); ok {
				return r, nil
			}
		}
		tag, err := fetchLatestRelease(context.WithoutCancel(ctx), repo)
		return storeRelease(repo, tag, err), nil
	})
	select {
	case res := <-ch:
		return res.Val.(Release)
	case <-ctx.Done():
		return Release{Err: ctx.Err()}
	}
}

// usableRelease reports the cached outcome when no request is due.
func usableRelease(repo string) (Release, bool) {
	releaseCacheMu.Lock()
	defer releaseCacheMu.Unlock()
	entry, hit := releaseCache[repo]
	now := time.Now()
	if hit && now.Sub(entry.fetched) < releaseTTL {
		return Release{Tag: entry.tag}, true
	}
	if hit && now.Before(entry.retryAt) {
		return Release{Tag: entry.tag, Err: entry.err}, true
	}
	return Release{}, false
}

func storeRelease(repo, tag string, err error) Release {
	releaseCacheMu.Lock()
	defer releaseCacheMu.Unlock()
	now := time.Now()
	entry := releaseCache[repo]
	if err != nil {
		slog.Warn("GitHub release lookup failed", "repo", repo, "lastKnown", entry.tag, "error", err)
		entry.err = err
		entry.retryAt = now.Add(releaseRetryDelay)
	} else {
		entry = cachedRelease{tag: tag, fetched: now}
	}
	releaseCache[repo] = entry
	if len(releaseCache) >= releaseCacheSweep {
		sweepReleaseCacheLocked(now)
	}
	return Release{Tag: entry.tag, Err: err}
}

// fetchLatestRelease asks GitHub. A 404 is an answer (no releases), not an error.
func fetchLatestRelease(ctx context.Context, repo string) (string, error) {
	if err := ghlimit.Err(); err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, releaseFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet,
		GitHubAPIBase+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "docked")

	resp, err := ghlimit.Do(http.DefaultClient, req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if resp.StatusCode != http.StatusOK {
		if err := ghlimit.Err(); err != nil {
			return "", err
		}
		return "", fmt.Errorf("GitHub API returned status %d", resp.StatusCode)
	}

	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	if payload.TagName == "" {
		return "", errors.New("GitHub release has no tag name")
	}
	return payload.TagName, nil
}

// DockhandRepo is the GitHub repo the dockhand runner agent releases live in.
const DockhandRepo = "dockedapp/dockhand"

// LatestDockhandVersion returns the bare version (leading "v" stripped) used
// by install scripts and docker run snippets, or "latest" on lookup failure —
// exactly Node's createEnrollment/serveInstallScript fallback.
func LatestDockhandVersion(ctx context.Context, skipCache bool) string {
	if tag, ok := LatestReleaseTag(ctx, DockhandRepo, skipCache); ok {
		if len(tag) > 0 && tag[0] == 'v' {
			tag = tag[1:]
		}
		return tag
	}
	return "latest"
}
