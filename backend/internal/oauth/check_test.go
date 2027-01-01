package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestCheckTriesTheClientWithAMadeUpCode(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		name, secret string
		status       int
		answer       string
		works        *bool
		reason       string
	}{
		{"the code is refused", "s", 400, `{"error":"invalid_grant"}`, &yes, ""},
		{"a wrong client", "s", 400, `{"error":"invalid_client","error_description":"Unknown client"}`, &no, "client ID and secret (Unknown client)"},
		{"a client that may not", "s", 403, `{"error":"unauthorized_client"}`, &no, "does not accept this client ID and secret"},
		{"401 without a code", "s", 401, ``, &no, "does not accept this client ID and secret"},
		{"something else", "s", 400, `{"error":"invalid_request"}`, nil, "could not be checked. The provider answered “invalid_request”"},
		{"no sense", "s", 500, `<html>`, &no, "makes no sense, with status 500"},
		{"a redirect", "s", 307, ``, &no, "makes no sense, with status 307"},
		{"the code is accepted", "s", 200, `{}`, &no, "accepted a code that does not exist"},
		{"no secret", "", 0, ``, nil, "Enter the client ID and secret"},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked, led := 0, 0
			var form url.Values
			elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { led++ }))
			defer elsewhere.Close()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				base := "http://" + r.Host
				if r.URL.Path != "/token" {
					_ = json.NewEncoder(w).Encode(DiscoveryDoc{Issuer: base, AuthorizationEndpoint: base + "/a", TokenEndpoint: base + "/token"})
					return
				}
				asked++
				_ = r.ParseForm()
				form = r.PostForm
				w.Header().Set("Location", elsewhere.URL)
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.answer))
			}))
			defer srv.Close()
			got := NewProvider("", "test", "", "docked", c.secret, srv.URL, nil).Check(t.Context(), "https://docked.example.com/back")
			if (got.Works == nil) != (c.works == nil) || (got.Works != nil && *got.Works != *c.works) || !strings.Contains(got.Reason, c.reason) ||
				(c.reason == "" && got.Reason != "") {
				t.Fatalf("works %v, reason %q", got.Works, got.Reason)
			}
			if led != 0 {
				t.Fatal("the secret followed a redirect")
			}
			if c.secret == "" {
				if asked != 0 {
					t.Fatal("asked without a secret")
				}
				return
			}
			if asked != 1 || form.Get("client_id") != "docked" || form.Get("client_secret") != "s" ||
				form.Get("redirect_uri") != "https://docked.example.com/back" || form.Get("grant_type") != "authorization_code" {
				t.Fatalf("asked %d times, last with %v", asked, form)
			}
		})
	}
}

func TestCheckExplainsAnAddressThatDoesNotWork(t *testing.T) {
	answer := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if answer == "" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.Write([]byte(answer))
	}))
	check := func(address, reason string) {
		t.Helper()
		got := NewProvider("", "test", "", "docked", "s", address, nil).Check(t.Context(), "")
		if got.Works == nil || *got.Works || !strings.Contains(got.Reason, reason) {
			t.Errorf("%s: works %v, reason %q, want %q", address, got.Works, got.Reason, reason)
		}
	}
	check(srv.URL, "it answered with status 404")
	answer = "<html>"
	check(srv.URL, "no OpenID Connect settings at this address")
	answer = `{"issuer":"x","authorization_endpoint":"https://x.example.com"}`
	check(srv.URL, "no token_endpoint")
	answer = `{"issuer":"x","authorization_endpoint":"https://x.example.com","token_endpoint":"file:///etc/passwd"}`
	check(srv.URL, "an address that is not valid")
	srv.Close()
	check(srv.URL, "it refused the connection")
	check("file:///etc/passwd", "must start with http")
	check("", "must start with http")
}

func TestOpenidIsAlwaysAskedFor(t *testing.T) {
	for raw, want := range map[string][]string{
		"":                     {"openid", "profile", "email"},
		"profile, groups":      {"openid", "profile", "groups"},
		"email,openid,profile": {"email", "openid", "profile"},
	} {
		if got := NewProvider("generic_oidc", "sso", "", "c", "s", "https://x.example.com", splitScopes(raw)).Scopes; !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", raw, got, want)
		}
	}
}
