package handlers

// OAuth/SSO REST routes ported from Node's oauthController.js (phase 7d):
// provider listing, flow initiation (302 to the IdP), callback (code exchange,
// ID-token validation, account resolution, cookie handoff), and password-
// confirmed account linking. Node keeps the edge oauthLimiter and forwards
// these through utils/goRunnerProxy.js, so envelopes and redirect targets
// must match Node exactly.

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/limit"
	"github.com/dockedapp/backend/internal/oauth"
)

// oauthRedirectTarget is the client-side landing page for the OAuth flow.
const oauthRedirectTarget = "/auth/oauth/complete"

// oauthStateCookieName binds an OAuth login to the browser that started it.
// The state param alone proves the state row exists, not that this browser
// initiated the flow; the HttpOnly cookie (set on login initiation, checked
// on callback) closes that login-CSRF gap.
const oauthStateCookieName = "docked_oauth_state"

// requestProtocol mirrors Node's `req.get("x-forwarded-proto") || req.protocol`
// (trust proxy is enabled, so req.protocol follows the forwarded header).
func requestProtocol(r *http.Request) string {
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		return p
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// requestHost mirrors Node's `req.get("x-forwarded-host") || req.get("host")`.
func requestHost(r *http.Request) string {
	if h := r.Header.Get("X-Forwarded-Host"); h != "" {
		return h
	}
	return r.Host
}

// GetOAuthProviders lists configured SSO providers for the login page.
// Public endpoint (Node puts it behind publicLimiter).
func GetOAuthProviders(registry *oauth.Registry, database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		registry.EnsureFresh(r.Context())
		if !registry.Known() {
			// Unknown is not the same as empty: advertising allowLocalLogin:true
			// here would tell the login page there is a working password door
			// when storage simply could not be read.
			writeRunnerJSON(w, http.StatusOK, map[string]any{
				"success":         false,
				"error":           "Authentication providers are temporarily unavailable",
				"providers":       []any{},
				"allowLocalLogin": false,
			})
			return
		}
		if !registry.Enabled() {
			writeRunnerJSON(w, http.StatusOK, map[string]any{
				"success":         true,
				"providers":       []any{},
				"allowLocalLogin": true,
			})
			return
		}

		providers := registry.ConfiguredProviders()

		// DB system setting wins over the env-var default (Node parity).
		allowLocalLogin := registry.AllowLocalLoginDefault()
		if dbValue, err := db.GetSystemSetting(r.Context(), database, "oauth_allow_local_login"); err == nil && dbValue != nil {
			allowLocalLogin = *dbValue != "false"
		}

		out := make([]map[string]any, 0, len(providers))
		for _, p := range providers {
			out = append(out, map[string]any{"name": p.Name, "displayName": p.DisplayName})
		}
		writeRunnerJSON(w, http.StatusOK, map[string]any{
			"success":         true,
			"providers":       out,
			"allowLocalLogin": allowLocalLogin,
		})
	}
}

// OAuthLogin initiates the SSO flow: generate state/PKCE/nonce, persist them,
// and 302 the browser to the provider's authorization endpoint.
func OAuthLogin(registry *oauth.Registry, cfg config.OAuthConfig, database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		registry.EnsureFresh(r.Context())
		if !registry.Known() {
			runnerFail(w, http.StatusServiceUnavailable, "Authentication is temporarily unavailable")
			return
		}
		if !registry.Enabled() {
			runnerFail(w, http.StatusBadRequest, "No OAuth providers are configured")
			return
		}

		providerName := r.URL.Query().Get("provider")
		if providerName == "" {
			providerName = cfg.Provider
		}
		if providerName == "" {
			runnerFail(w, http.StatusBadRequest, "No OAuth provider specified")
			return
		}

		provider := registry.GetProvider(providerName)
		if provider == nil {
			runnerFail(w, http.StatusBadRequest, fmt.Sprintf("OAuth provider '%s' is not configured", providerName))
			return
		}

		authorizationURL, err := startOAuthFlow(w, r, database, provider, nil)
		if err != nil {
			slog.Error("Failed to initiate OAuth login", "error", err.Error())
			oauthInternalError(w)
			return
		}

		slog.Info("OAuth login initiated")
		http.Redirect(w, r, authorizationURL, http.StatusFound)
	}
}

// CallbackURL is where a provider sends people back to.
func CallbackURL(r *http.Request) string {
	return fmt.Sprintf("%s://%s/api/auth/oauth/callback", requestProtocol(r), requestHost(r))
}

// startOAuthFlow stores the state, PKCE verifier and nonce of a new redirect,
// ties it to this browser with a cookie and returns the provider's address.
// link is set when a signed-in user is connecting their account.
func startOAuthFlow(w http.ResponseWriter, r *http.Request, database *sql.DB, provider *oauth.Provider, link *auth.TokenClaims) (string, error) {
	codeVerifier, codeChallenge, err := oauth.GeneratePKCE()
	if err != nil {
		return "", err
	}
	state, err := oauth.GenerateHexRandom()
	if err != nil {
		return "", err
	}
	nonce, err := oauth.GenerateHexRandom()
	if err != nil {
		return "", err
	}
	callbackURL := CallbackURL(r)
	if link != nil {
		err = db.CreateOAuthLinkState(r.Context(), database, state, codeVerifier, nonce, &callbackURL, provider.Ref(), link.UserID, link.TokenVersion)
	} else {
		err = db.CreateOAuthState(r.Context(), database, state, codeVerifier, nonce, &callbackURL, provider.Ref())
	}
	if err != nil {
		return "", fmt.Errorf("store OAuth state: %w", err)
	}

	// Browser binding for the callback (login-CSRF guard): only the browser
	// that started this flow presents the matching cookie.
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    state,
		Path:     "/api/auth/oauth",
		MaxAge:   600,
		HttpOnly: true,
		Secure:   auth.SecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
	return provider.AuthorizationURL(r.Context(), state, codeChallenge, nonce, callbackURL)
}

// OAuthConnect handles POST /auth/oauth/connect: a signed-in user starts
// connecting their account, or replacing its connection, and gets the address to
// open. The identity will be able to sign in, so a session alone is not enough:
// it takes the current password. Refusals are never 401, which would tell the
// web app that the session has ended.
func OAuthConnect(registry *oauth.Registry, database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := auth.SessionFrom(r.Context())
		if !ok {
			runnerFail(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		body, ok := decodeJSONUpTo(w, r, signInBodyBytes)
		if !ok {
			return
		}
		user, err := db.GetUserByID(r.Context(), database, session.UserID)
		if err != nil || user == nil {
			internalFail(w)
			return
		}
		if user.PasswordHash.String == "" {
			runnerFail(w, http.StatusForbidden, "This account has no password. Ask an admin to set one before you connect single sign-on.")
			return
		}
		password := asString(body["currentPassword"])
		if password == "" {
			runnerFail(w, http.StatusBadRequest, "Enter your current password.")
			return
		}
		switch err := auth.ConfirmPassword(r.Context(), user, password); {
		case errors.Is(err, auth.ErrTooManyAttempts):
			runnerFail(w, http.StatusTooManyRequests, "Too many tries. Try again in a few minutes.")
			return
		case errors.Is(err, auth.ErrBusy):
			runnerFail(w, http.StatusTooManyRequests, err.Error())
			return
		case err != nil:
			runnerFail(w, http.StatusForbidden, "The current password is incorrect.")
			return
		}
		registry.EnsureFresh(r.Context())
		provider := registry.GetProvider(asString(body["provider"]))
		if provider == nil {
			runnerFail(w, http.StatusBadRequest, "That sign-in provider is not set up")
			return
		}
		address, err := startOAuthFlow(w, r, database, provider, session)
		if err != nil {
			slog.Error("could not start connecting an account", "error", err.Error())
			runnerFail(w, http.StatusBadGateway, "The sign-in provider could not be reached")
			return
		}
		runnerOK(w, http.StatusOK, map[string]any{"url": address})
	}
}

// oauthAccountPage is where a finished Connect returns to.
const oauthAccountPage = "/settings/account"

// finishConnect links the identity to the user who started the redirect and
// returns the message to show when it cannot. That user must still be signed in
// to this browser, with the sessions they had when they started: otherwise
// whoever held an ended session could connect an identity of their own.
func finishConnect(r *http.Request, database *sql.DB, state *db.OAuthStateRow, provider db.ProviderRef, subject string) string {
	ctx, userID := r.Context(), state.LinkUserID.Int64
	user, err := db.GetUserByID(ctx, database, userID)
	if err != nil {
		slog.Error("could not connect an account", "error", err.Error())
		return "Your account could not be connected. Try again."
	}
	if user == nil || user.Disabled == 1 || !state.LinkTokenVersion.Valid ||
		state.LinkTokenVersion.Int64 != user.TokenVersion || !auth.HasSession(r, database, user) {
		return "Your session ended before the account was connected. Sign in and connect it again."
	}
	taken, err := db.GetUserByOAuthID(ctx, database, provider, subject)
	if err != nil {
		slog.Error("could not connect an account", "error", err.Error())
		return "Your account could not be connected. Try again."
	}
	if taken != nil && taken.ID != userID {
		return db.ErrIdentityTaken.Error()
	}
	if err := db.LinkOAuthToUser(ctx, database, userID, user.TokenVersion, provider, subject, false); err != nil {
		if told := tellable(err); told != nil {
			return told.Error()
		}
		slog.Error("could not connect an account", "error", err.Error())
		return "Your account could not be connected. Try again."
	}
	return ""
}

// OAuthCallback handles the IdP redirect-back: state consumption, code
// exchange, ID-token validation, account resolution, and the cookie handoff
// to the client landing page.
func OAuthCallback(registry *oauth.Registry, cfg config.OAuthConfig, database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		registry.EnsureFresh(r.Context())

		q := r.URL.Query()
		code := q.Get("code")
		state := q.Get("state")
		oauthError := q.Get("error")
		// Node reads error_description but every message branch overrides it;
		// the mapping table below is the effective behavior.

		frontendBase := fmt.Sprintf("%s://%s", requestProtocol(r), requestHost(r))
		redirectErr := func(message string) {
			slog.Warn("sign-in refused", "method", "single sign-on", "address", limit.ClientFrom(r.Context()).Address, "reason", message)
			http.Redirect(w, r,
				frontendBase+oauthRedirectTarget+"?error="+url.QueryEscape(message), http.StatusFound)
		}

		// Provider-reported errors (user denied, IdP failure, ...).
		if oauthError != "" {
			redirectErr(oauthProviderErrorMessage(oauthError))
			return
		}

		if code == "" || state == "" {
			redirectErr("Missing authorization code or state parameter")
			return
		}

		// Login-CSRF guard: the callback must carry the same state in the
		// HttpOnly cookie set when this browser initiated the flow. A
		// borrowed or guessed state param alone cannot complete a login.
		stateCookie, cerr := r.Cookie(oauthStateCookieName)
		if cerr != nil || stateCookie.Value == "" ||
			subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(state)) != 1 {
			redirectErr("Invalid or expired login session. Please try again.")
			return
		}
		// Single use: clear it whether or not the rest of the flow succeeds.
		http.SetCookie(w, &http.Cookie{
			Name:     oauthStateCookieName,
			Value:    "",
			Path:     "/api/auth/oauth",
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   auth.SecureRequest(r),
			SameSite: http.SameSiteLaxMode,
		})

		storedState, err := db.ConsumeOAuthState(r.Context(), database, state)
		if err != nil {
			slog.Error("OAuth callback failed", "error", err.Error())
			redirectErr("Authentication failed. Please try again or contact your administrator.")
			return
		}
		if storedState == nil {
			redirectErr("Invalid or expired login session. Please try again.")
			return
		}

		// Provider from stored state; env fallback covers in-flight upgrades.
		providerName := cfg.Provider
		if storedState.ProviderName.Valid && storedState.ProviderName.String != "" {
			providerName = storedState.ProviderName.String
		}
		provider := registry.GetProvider(providerName)
		if provider == nil {
			redirectErr("OAuth provider not available")
			return
		}
		// One with the same name may have taken its place since. Its answers are
		// about other people.
		if provider.ID != storedState.ProviderID {
			redirectErr(db.ErrProviderGone.Error())
			return
		}

		// Another provider may have sent the browser here (RFC 9207). The code is
		// then not for this one, and must not be sent to it.
		if q.Has("iss") {
			if err := provider.CheckIssuer(r.Context(), q["iss"]); err != nil {
				redirectErr(catchAllRedirectMessage(err))
				return
			}
		}

		redirectURI := ""
		if storedState.RedirectURI.Valid {
			redirectURI = storedState.RedirectURI.String
		}

		tokenResponse, err := provider.ExchangeCode(r.Context(), code, storedState.CodeVerifier, redirectURI)
		if err != nil {
			redirectErr(catchAllRedirectMessage(err))
			return
		}
		if tokenResponse.AccessToken == "" {
			redirectErr("Failed to obtain access token from provider")
			return
		}

		// Required: without it, nothing ties the answer to this sign-in (nonce) and
		// this app (audience).
		idTokenClaims, err := provider.ValidateIDToken(r.Context(), tokenResponse.IDToken, storedState.Nonce)
		if err != nil {
			redirectErr(catchAllRedirectMessage(err))
			return
		}

		rawUserInfo := provider.GetUserInfo(r.Context(), tokenResponse.AccessToken)

		normalizedUser, err := provider.NormalizeUserInfo(rawUserInfo, idTokenClaims)
		if err != nil {
			redirectErr(catchAllRedirectMessage(err))
			return
		}

		if storedState.LinkUserID.Valid {
			target := frontendBase + oauthAccountPage + "?sso=connected"
			if msg := finishConnect(r, database, storedState, provider.Ref(), normalizedUser.ID); msg != "" {
				target = frontendBase + oauthAccountPage + "?ssoError=" + url.QueryEscape(msg)
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}

		result, err := resolveOAuthUser(r, registry, database, provider, normalizedUser)
		if err != nil {
			redirectErr(catchAllRedirectMessage(err))
			return
		}

		if result.link != nil {
			// Nothing about the pending connection goes into the address: a link
			// that carried it could be sent to someone else, whose password would
			// then connect the sender's identity to their account.
			linkToken, terr := oauth.GenerateHexRandom()
			if terr == nil {
				terr = db.CreatePendingLink(r.Context(), database, linkToken, *result.link)
			}
			if terr != nil {
				slog.Error("OAuth callback failed", "error", terr.Error())
				redirectErr("Authentication failed. Please try again or contact your administrator.")
				return
			}
			setLinkCookie(w, r, linkToken)
			http.Redirect(w, r, frontendBase+oauthRedirectTarget, http.StatusFound)
			return
		}

		token, _, terr := auth.GenerateTokens(result.ID, result.Username, result.Role, result.TokenVersion)
		if terr != nil {
			slog.Error("OAuth callback failed", "error", terr.Error())
			redirectErr("Authentication failed. Please try again or contact your administrator.")
			return
		}

		slog.Info("signed in", "userID", result.ID, "provider", providerName, "address", limit.ClientFrom(r.Context()).Address)
		if luerr := db.UpdateLastLogin(r.Context(), database, result.Username); luerr != nil {
			slog.Warn("Failed to update last login for OAuth user", "error", luerr.Error())
		}
		if uerr := db.RecordSSOSignIn(r.Context(), database, provider.Ref(), result.ID); uerr != nil {
			slog.Warn("Failed to note the use of a connection", "error", uerr.Error())
		}

		// The token goes into an HttpOnly cookie. The cookies below hold nothing
		// secret: the landing page reads them to learn who signed in and which
		// session cookie to use, then clears them.
		marker, _, ok := auth.StartCookieSession(w, r, token)
		if !ok {
			redirectErr("Authentication failed. Please try again or contact your administrator.")
			return
		}
		cookieOpts := &http.Cookie{
			Path:     "/",
			HttpOnly: false,
			Secure:   auth.SecureRequest(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   60,
		}
		for _, c := range []struct{ name, value string }{
			{"authToken", marker},
			{"username", result.Username},
			{"userRole", result.Role},
			{"instanceAdmin", fmt.Sprintf("%t", result.InstanceAdmin)},
		} {
			ck := *cookieOpts
			ck.Name, ck.Value = c.name, c.value
			http.SetCookie(w, &ck)
		}

		http.Redirect(w, r, frontendBase+oauthRedirectTarget, http.StatusFound)
	}
}

// oauthLinkCookieName holds the token of a pending connection. Only the browser
// that signed in at the provider has it: no page can read it, and no other site
// can make the browser send it.
const oauthLinkCookieName = "docked_oauth_link"

func setLinkCookie(w http.ResponseWriter, r *http.Request, value string) {
	age := int(db.PendingLinkLifetime / time.Second)
	if value == "" {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oauthLinkCookieName,
		Value:    value,
		Path:     "/api/auth/oauth",
		MaxAge:   age,
		HttpOnly: true,
		Secure:   auth.SecureRequest(r),
		SameSite: http.SameSiteStrictMode,
	})
}

// pendingLink finds the connection this browser may finish. Its provider must
// still be the one the identity came from.
func pendingLink(r *http.Request, registry *oauth.Registry, database *sql.DB) (token string, link *db.PendingLink, user *db.UserRow, provider *oauth.Provider, err error) {
	cookie, err := r.Cookie(oauthLinkCookieName)
	if err != nil || cookie.Value == "" {
		return "", nil, nil, nil, db.ErrPendingLinkGone
	}
	link, user, err = db.GetPendingLink(r.Context(), database, cookie.Value)
	if err != nil {
		return "", nil, nil, nil, err
	}
	registry.EnsureFresh(r.Context())
	provider = registry.GetProvider(link.Provider.Name)
	if provider == nil || provider.ID != link.Provider.ID || db.NormalizeIssuer(provider.IssuerURL) != link.Provider.Issuer {
		return "", nil, nil, nil, db.ErrPendingLinkGone
	}
	return cookie.Value, link, user, provider, nil
}

// linkFailed answers a pending connection that cannot go on, and drops the
// cookie of one that is over.
func linkFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, db.ErrPendingLinkGone) {
		setLinkCookie(w, r, "")
		runnerFail(w, http.StatusBadRequest, err.Error())
		return
	}
	if told := tellable(err); told != nil {
		setLinkCookie(w, r, "")
		runnerFail(w, http.StatusBadRequest, told.Error())
		return
	}
	slog.Error("Account linking failed", "error", err.Error())
	runnerFail(w, http.StatusInternalServerError, "Account linking failed")
}

// OAuthPendingLink tells the landing page which account waits for its password.
func OAuthPendingLink(registry *oauth.Registry, database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		_, _, user, provider, err := pendingLink(r, registry, database)
		if err != nil {
			linkFailed(w, r, err)
			return
		}
		runnerOK(w, http.StatusOK, map[string]any{"username": user.Username, "provider": provider.DisplayName})
	}
}

// OAuthCancelLink forgets the pending connection of this browser.
func OAuthCancelLink(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(oauthLinkCookieName); err == nil {
			if err := db.CancelPendingLink(r.Context(), database, cookie.Value); err != nil {
				linkFailed(w, r, err)
				return
			}
			setLinkCookie(w, r, "")
		}
		runnerOK(w, http.StatusOK, map[string]any{})
	}
}

// OAuthLink connects the pending identity of this browser to its account, when
// given the account's password, and signs in. A wrong password leaves it pending;
// auth.ConfirmPassword limits the tries.
func OAuthLink(registry *oauth.Registry, database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		body, ok := decodeJSONUpTo(w, r, signInBodyBytes)
		if !ok {
			return
		}
		password := asString(body["password"])
		if password == "" {
			runnerFail(w, http.StatusBadRequest, "Enter the password of the account.")
			return
		}
		linkToken, link, user, _, err := pendingLink(r, registry, database)
		if err != nil {
			linkFailed(w, r, err)
			return
		}
		ctx := auth.WithIdentity(r.Context(), fmt.Sprintf("%q %q %q", link.Provider.Name, link.Provider.Issuer, link.Subject))
		if err := auth.ConfirmPassword(ctx, user, password); err != nil {
			if errors.Is(err, auth.ErrTooManyAttempts) || errors.Is(err, auth.ErrBusy) {
				runnerFail(w, http.StatusTooManyRequests, err.Error())
			} else {
				slog.Warn("wrong password while connecting single sign-on", "user", user.Username, "provider", link.Provider.Name)
				runnerFail(w, http.StatusUnauthorized, "Incorrect password")
			}
			return
		}
		if err := db.FinishPendingLink(r.Context(), database, linkToken); err != nil {
			linkFailed(w, r, err)
			return
		}
		setLinkCookie(w, r, "")
		slog.Info("single sign-on connected", "user", user.Username, "provider", link.Provider.Name)

		accessToken, refreshToken, terr := auth.GenerateTokens(user.ID, user.Username, user.Role, user.TokenVersion)
		if terr != nil {
			slog.Error("Account linking failed", "error", terr.Error())
			runnerFail(w, http.StatusInternalServerError, "Account linking failed")
			return
		}

		if luerr := db.UpdateLastLogin(r.Context(), database, user.Username); luerr != nil {
			slog.Warn("Failed to update last login", "error", luerr.Error())
		}

		writeRunnerJSON(w, http.StatusOK, map[string]any{
			"success":       true,
			"token":         accessToken,
			"refreshToken":  refreshToken,
			"username":      user.Username,
			"role":          user.Role,
			"instanceAdmin": user.InstanceAdmin == 1,
		})
	}
}

// errAccountDisabled refuses SSO for an account an admin has disabled.
var errAccountDisabled = signInRefusal("This account is disabled. Ask an admin for help.")

// signInRefusal is a reason the person signing in can do something about, so the
// landing page shows it as it is. Any other error only says that it failed.
type signInRefusal string

func (e signInRefusal) Error() string { return string(e) }

// tellable returns the part of an error that may be shown, or nil.
func tellable(err error) error {
	var refusal signInRefusal
	switch {
	case errors.As(err, &refusal):
		return refusal
	case errors.Is(err, db.ErrProviderGone):
		return db.ErrProviderGone
	case errors.Is(err, db.ErrIdentityTaken):
		return db.ErrIdentityTaken
	}
	return nil
}

// oauthResolvedUser is the outcome of account resolution: either a resolved
// local account or the connection that waits for the password of the account
// that has the name or email already.
type oauthResolvedUser struct {
	ID            int64
	Username      string
	Role          string
	InstanceAdmin bool
	TokenVersion  int64
	link          *db.PendingLink
}

// resolveOAuthUser ports oauthController.resolveOAuthUser: linked identity →
// email match → username collision (either may offer to connect) → auto-register.
func resolveOAuthUser(r *http.Request, registry *oauth.Registry, database *sql.DB,
	provider *oauth.Provider, user *oauth.NormalizedUser) (*oauthResolvedUser, error) {
	ctx := r.Context()
	providerName := provider.Name

	// 1. Existing linked account.
	existing, err := db.GetUserByOAuthID(ctx, database, provider.Ref(), user.ID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if existing.Disabled == 1 {
			return nil, errAccountDisabled
		}
		return &oauthResolvedUser{
			ID: existing.ID, Username: existing.Username, Role: existing.Role,
			InstanceAdmin: existing.InstanceAdmin == 1, TokenVersion: existing.TokenVersion,
		}, nil
	}

	// 2. Email match. An explicitly unverified email is never trusted for
	// account matching: an attacker who registers the victim's address at
	// the IdP (without the provider verifying it) must not be able to
	// claim the victim's local account.
	if user.Email != "" && !(user.EmailVerified != nil && !*user.EmailVerified) {
		byEmail, err := db.GetUserByEmail(ctx, database, user.Email)
		if err != nil {
			return nil, err
		}
		if byEmail != nil {
			return offerLink(ctx, database, provider, user, byEmail)
		}
	}

	// 3. Username collision. Same rule as the email match: only accounts
	// with a password may be claimed (via the password-confirmation link
	// flow); passwordless accounts are never auto-linked.
	if auth.UsernameTooLong(user.Username) {
		user.Username = string([]rune(user.Username)[:auth.MaxUsernameLength])
	}
	similar, err := db.SimilarUsername(ctx, database, user.Username, 0)
	if err != nil {
		return nil, err
	}
	var byName *db.UserRow
	if similar != "" {
		if byName, err = db.GetUserByUsername(ctx, database, similar); err != nil {
			return nil, err
		}
	}
	if byName != nil {
		return offerLink(ctx, database, provider, user, byName)
	}

	// 4. Auto-register. The first-user privilege is decided atomically by
	// the insert itself (a count-then-insert check raced: two concurrent
	// first logins could both become instance admin).
	settings := registry.ProviderSettings(providerName)
	if !settings.AutoRegister {
		return nil, signInRefusal("You have no account here yet. Ask an admin to create one.")
	}

	var emailArg *string
	if user.Email != "" {
		emailArg = &user.Email
	}
	newID, isFirstUser, err := db.CreateOAuthUser(ctx, database, user.Username, emailArg,
		provider.Ref(), user.ID, settings.DefaultRole)
	if err != nil {
		return nil, err
	}
	slog.Info("Created new OAuth user", "username", user.Username, "provider", providerName, "firstUser", isFirstUser)

	return &oauthResolvedUser{
		ID: newID, Username: user.Username, Role: settings.DefaultRole, InstanceAdmin: isFirstUser,
	}, nil
}

// offerLink answers a first sign-in whose email or username belongs to an
// account. A match proves nothing, so the account's password has to connect the
// two; without that possibility an admin has to help. Connections to other
// providers do not matter.
func offerLink(ctx context.Context, database *sql.DB, provider *oauth.Provider,
	identity *oauth.NormalizedUser, account *db.UserRow) (*oauthResolvedUser, error) {
	if account.Disabled == 1 {
		return nil, errAccountDisabled
	}
	connected, err := db.IsConnected(ctx, database, provider.Ref(), account.ID)
	if err != nil {
		return nil, err
	}
	if connected {
		return nil, signInRefusal(fmt.Sprintf("An account named %s already exists and is connected to another account at %s. Ask an admin for help.", account.Username, provider.DisplayName))
	}
	if account.PasswordHash.String == "" {
		return nil, signInRefusal(fmt.Sprintf("An account named %s already exists, but it has no password to confirm that it is yours. Ask an admin to set one.", account.Username))
	}
	return &oauthResolvedUser{link: &db.PendingLink{UserID: account.ID, TokenVersion: account.TokenVersion,
		Provider: provider.Ref(), Subject: identity.ID}}, nil
}

// oauthProviderErrorMessage maps provider callback error codes to user
// messages (Node's handleCallback branch chain).
func oauthProviderErrorMessage(oauthError string) string {
	switch oauthError {
	case "access_denied":
		return "Sign-in was cancelled."
	case "invalid_request":
		return "Invalid sign-in request. Please try again."
	case "unauthorized_client":
		return "Sign-in service configuration error. Please contact your administrator."
	case "server_error", "temporarily_unavailable":
		return "Sign-in service is temporarily unavailable. Please try again later."
	default:
		return "Sign-in failed. Please try again or contact your administrator."
	}
}

// catchAllRedirectMessage mirrors the callback catch-block message mapping.
func catchAllRedirectMessage(err error) string {
	msg := err.Error()
	switch {
	case tellable(err) != nil:
		return tellable(err).Error()
	case strings.Contains(msg, "Token exchange failed"):
		return "Unable to complete sign-in. The sign-in service may be experiencing issues. Please try again."
	case strings.Contains(msg, "ID token validation failed"), errors.Is(err, oauth.ErrWrongIssuer):
		return "Sign-in verification failed. Please try again or contact your administrator."
	case strings.Contains(msg, "SSO provider unavailable"):
		return "Sign-in service is currently unavailable. Please try again later."
	default:
		return "Authentication failed. Please try again or contact your administrator."
	}
}

// oauthInternalError reproduces Node's production error-handler envelope for
// unexpected failures inside initiateLogin (next(error) → errorHandler).
func oauthInternalError(w http.ResponseWriter) {
	writeRunnerJSON(w, http.StatusInternalServerError, map[string]any{
		"success":   false,
		"error":     "Internal server error",
		"errorCode": "INTERNAL_ERROR",
	})
}
