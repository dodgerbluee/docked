package oauth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
)

// problem is what is wrong with a provider's answer, in words an admin can read.
type problem string

func (p problem) Error() string { return string(p) }

// CheckResult is what Check found. Works is nil when the address answers, but
// the client ID and secret could not be checked. Reason is empty when it works.
type CheckResult struct {
	Works  *bool
	Reason string
}

func works(v bool, reason string) CheckResult { return CheckResult{Works: &v, Reason: reason} }

// checkClient does not follow a redirect with the client secret: it could lead
// to another server.
var checkClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Check tries the settings without anyone signing in. A made-up code shows
// whether the provider knows the client: it checks the client first, so only a
// complaint about the code means that the rest is right.
func (p *Provider) Check(ctx context.Context, redirectURI string) CheckResult {
	if !isWebAddress(p.IssuerURL) {
		return works(false, "The address must start with http:// or https://")
	}
	doc, err := fetchDiscovery(ctx, http.DefaultClient, buildDiscoveryURL(p.IssuerURL))
	if err == nil && (!isWebAddress(doc.AuthorizationEndpoint) || !isWebAddress(doc.TokenEndpoint) ||
		(doc.JWKSURI != "" && !isWebAddress(doc.JWKSURI))) {
		err = problem("its OpenID Connect settings have an address that is not valid")
	}
	if err != nil {
		return works(false, "The address does not work: "+reasonFor(err))
	}
	if p.ClientID == "" || p.ClientSecret == "" {
		return CheckResult{Reason: "The address works. Enter the client ID and secret to check those too."}
	}
	verifier, _, err := GeneratePKCE()
	if err != nil {
		return works(false, "The test could not be made. Try again.")
	}
	_, err = requestToken(ctx, checkClient, doc.TokenEndpoint, p.codeForm("docked-test", verifier, redirectURI))
	var no *refusal
	switch {
	case err == nil:
		return works(false, "The sign-in address accepted a code that does not exist, so something is wrong with it")
	case !errors.As(err, &no):
		return works(false, "The sign-in address did not answer: "+reasonFor(err))
	case no.code == "invalid_grant":
		return works(true, "")
	case no.code == "invalid_client" || no.code == "unauthorized_client" || no.status == http.StatusUnauthorized:
		return works(false, fmt.Sprintf("The provider does not accept this client ID and secret (%s)", short(no.detail, 200)))
	case no.code != "":
		return CheckResult{Reason: fmt.Sprintf(
			"The address works, but the client ID and secret could not be checked. The provider answered “%s”.", short(no.code, 60))}
	}
	return works(false, fmt.Sprintf("The sign-in address gave an answer that makes no sense, with status %d", no.status))
}

func isWebAddress(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// reasonFor says why a request failed.
func reasonFor(err error) string {
	var (
		known       problem
		dns         *net.DNSError
		certificate *tls.CertificateVerificationError
		timeout     net.Error
	)
	switch {
	case errors.As(err, &known):
		return known.Error()
	case errors.As(err, &timeout) && timeout.Timeout():
		return "it did not answer in time"
	case errors.As(err, &dns):
		return "its name could not be found"
	case errors.As(err, &certificate):
		return "its certificate is not trusted"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "it refused the connection"
	}
	return "it could not be reached"
}
