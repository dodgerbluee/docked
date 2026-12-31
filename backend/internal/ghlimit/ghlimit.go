// Package ghlimit shares GitHub's rate-limit state between the packages that
// call its API. The quota belongs to the caller's IP (or token), not to a
// repository, so one exhausted answer applies to every other lookup too.
package ghlimit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// maxPause bounds a bogus or skewed reset time; GitHub's window is one hour.
const maxPause = time.Hour

var (
	mu    sync.Mutex
	until time.Time
)

// Do sends a GitHub API GET with the optional GITHUB_TOKEN and records an
// exhausted quota. Some organizations reject certain tokens even for public
// repositories; those requests are repeated without the token.
func Do(client *http.Client, req *http.Request) (*http.Response, error) {
	token := os.Getenv("GITHUB_TOKEN")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if token != "" && rejectedByOrgPolicy(resp) {
		resp.Body.Close()
		retry := req.Clone(req.Context())
		retry.Header.Del("Authorization")
		// Not observed: the anonymous quota is separate, and running out of it
		// must not pause lookups the token can still make.
		return client.Do(retry)
	}
	observe(resp)
	return resp, nil
}

// rejectedByOrgPolicy recognizes the organization token-policy 403. The body
// is left readable.
func rejectedByOrgPolicy(resp *http.Response) bool {
	if resp.StatusCode != http.StatusForbidden {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	var payload struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &payload)
	return strings.Contains(payload.Message, "organization") &&
		(strings.Contains(payload.Message, "forbids") || strings.Contains(payload.Message, "fine-grained"))
}

// observe records an exhausted quota. A 403 without rate-limit headers is an
// access problem with that one repository and does not pause anything.
func observe(resp *http.Response) {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		return
	}
	now := time.Now()
	var next time.Time
	if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 {
		next = now.Add(time.Duration(secs) * time.Second)
	} else if resp.Header.Get("X-RateLimit-Remaining") == "0" {
		next = now.Add(time.Minute)
		if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			if at := time.Unix(reset, 0); at.After(now) {
				next = at
			}
		}
	} else {
		return
	}
	if limit := now.Add(maxPause); next.After(limit) {
		next = limit
	}
	mu.Lock()
	defer mu.Unlock()
	if next.After(until) {
		until = next
	}
}

// Err returns a descriptive error while the quota is exhausted, nil otherwise.
func Err() error {
	mu.Lock()
	defer mu.Unlock()
	if !time.Now().Before(until) {
		return nil
	}
	return fmt.Errorf("GitHub API rate limit reached; lookups resume at %s (set GITHUB_TOKEN to raise the limit)",
		until.Local().Format("15:04"))
}

// Reset forgets the recorded state.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	until = time.Time{}
}
