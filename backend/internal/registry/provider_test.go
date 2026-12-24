package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// fakeRegistry serves just enough of the Docker Registry v2 API for
// remote.Get: a /v2/ ping and manifest fetches.
func fakeRegistry(t *testing.T, manifest []byte, status int) *httptest.Server {
	t.Helper()
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/":
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, "{}")
		case strings.HasPrefix(r.URL.Path, "/v2/library/test/manifests/"):
			if status != http.StatusOK {
				w.WriteHeader(status)
				fmt.Fprint(w, `{"errors":[{"code":"MANIFEST_UNKNOWN"}]}`)
				return
			}
			sum := sha256.Sum256(manifest)
			w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
			w.Header().Set("Docker-Content-Digest", "sha256:"+hex.EncodeToString(sum[:]))
			w.WriteHeader(http.StatusOK)
			w.Write(manifest)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestFetchIndexDigest(t *testing.T) {
	manifest := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[]}`)
	sum := sha256.Sum256(manifest)
	want := "sha256:" + hex.EncodeToString(sum[:])

	srv := fakeRegistry(t, manifest, http.StatusOK)
	defer srv.Close()

	ref := strings.TrimPrefix(srv.URL, "https://") + "/library/test:latest"
	got, err := fetchIndexDigest(context.Background(), ref, remote.WithTransport(srv.Client().Transport))
	if err != nil {
		t.Fatalf("fetchIndexDigest: %v", err)
	}
	if *got != want {
		t.Errorf("digest = %q, want %q", *got, want)
	}
}

func TestFetchIndexDigestNotFound(t *testing.T) {
	srv := fakeRegistry(t, nil, http.StatusNotFound)
	defer srv.Close()

	ref := strings.TrimPrefix(srv.URL, "https://") + "/library/test:latest"
	_, err := fetchIndexDigest(context.Background(), ref, remote.WithTransport(srv.Client().Transport))
	if err == nil {
		t.Fatal("expected error for 404")
	}
	var hsErr *HTTPStatusError
	if !errors.As(err, &hsErr) {
		t.Fatalf("expected HTTPStatusError, got %T: %v", err, err)
	}
	if hsErr.StatusCode != http.StatusNotFound {
		t.Errorf("StatusCode = %d, want 404", hsErr.StatusCode)
	}
}

// Credential-scoped caches: two different tokens must fingerprint differently
// (the GitLab digest cache key embeds this, so one user's private-image result
// is never served to another user's credentialless check).
// Docker Hub official single-word repos (nginx, redis, postgres) parse to a
// bare imageRepo with no slash; CanHandle must claim them or no provider ever
// checks them for updates.
func TestDockerHubCanHandle(t *testing.T) {
	p := NewDockerHubProvider(NewDigestCache(time.Hour))
	yes := []string{"nginx", "redis", "postgres", "library/nginx", "docker.io/library/nginx", "user/repo", "lscr.io/linuxserver/jellyfin"}
	for _, repo := range yes {
		if !p.CanHandle(repo) {
			t.Errorf("CanHandle(%q) = false, want true", repo)
		}
	}
	no := []string{"ghcr.io/foo/bar", "mcr.microsoft.com/dotnet/runtime", "k8s.gcr.io/pause"}
	for _, repo := range no {
		if p.CanHandle(repo) {
			t.Errorf("CanHandle(%q) = true, want false", repo)
		}
	}
}

func TestTokenFingerprint(t *testing.T) {
	if TokenFingerprint("") != "anon" {
		t.Error("empty token must fingerprint as anon")
	}
	a, b := TokenFingerprint("token-a"), TokenFingerprint("token-b")
	if a == b || a == "anon" || b == "anon" {
		t.Errorf("fingerprints must differ per credential: %q vs %q", a, b)
	}
	if TokenFingerprint("token-a") != a {
		t.Error("fingerprint must be deterministic")
	}
}

func TestDockerHubDeniedReferenceBackoff(t *testing.T) {
	p := NewDockerHubProvider(NewDigestCache(time.Hour))
	calls := 0
	p.fetch = func(ctx context.Context, ref string, options ...remote.Option) (*string, error) {
		calls++
		return nil, &HTTPStatusError{StatusCode: 401}
	}
	lookup := func(repo, tag string) {
		t.Helper()
		got, err := p.GetLatestDigest(context.Background(), repo, tag, Options{})
		if err != nil || got != nil {
			t.Fatalf("unexpected digest %v or error %v", got, err)
		}
	}
	lookup("werewolves-game", "local")
	lookup("docker.io/werewolves-game", "local")
	if calls != 1 {
		t.Fatal(calls)
	}
	lookup("werewolves-game", "latest")
	lookup("zenika-hub/alpine-chrome", "124")
	p.ClearCache("werewolves-game", "local")
	lookup("werewolves-game", "local")
	if calls != 4 {
		t.Fatal(calls)
	}
}

func TestScanRefreshesTagsOnceAndPreservesDenialBackoff(t *testing.T) {
	ctx := context.Background()
	p := NewDockerHubProvider(NewDigestCache(time.Hour))
	calls := 0
	p.fetch = func(_ context.Context, ref string, _ ...remote.Option) (*string, error) {
		calls++
		if ref == "private/app:dev" {
			return nil, &HTTPStatusError{StatusCode: 401}
		}
		d := fmt.Sprintf("sha256:%d", calls)
		return &d, nil
	}
	lookup := func(ctx context.Context, repo, tag, want string) {
		t.Helper()
		result, err := p.GetLatestDigest(ctx, repo, tag, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && result == nil {
			return
		}
		if result == nil || result.Digest == nil || *result.Digest != want {
			t.Fatalf("lookup %s:%s returned %+v, want %s (calls %d)", repo, tag, result, want, calls)
		}
	}
	lookup(ctx, "library/test", "latest", "sha256:1")
	lookup(ctx, "private/app", "dev", "")
	scan := BeginScan(ctx)
	lookup(scan, "library/test", "latest", "sha256:3")
	lookup(scan, "docker.io/library/test", "latest", "sha256:3")
	lookup(scan, "private/app", "dev", "")
	lookup(BeginScan(ctx), "library/test", "latest", "sha256:4")
	if calls != 4 {
		t.Fatalf("got %d requests", calls)
	}
}
