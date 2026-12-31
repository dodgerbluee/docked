package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/dockedapp/backend/internal/db"
)

// The web app keeps its token in an HttpOnly cookie, where page scripts cannot
// read it. What the page holds is a marker, "session.<token id>": it names the
// cookie to use and is worthless without it. Because the marker has to be sent
// in a header, a request forged by another site carries the cookie but not the
// marker and is refused.
//
// The token id is part of the cookie name, so two Docked servers on different
// ports of one host, which share cookies, do not overwrite each other.
//
// A session ends after 12 hours without a request, and 7 days after signing in
// at the latest. Using it moves the end: the cookie gets a new token with the
// same id.
//
// API clients are not affected: a token in the Authorization header works as before.
const (
	sessionIdle  = 12 * time.Hour
	sessionMax   = 7 * 24 * time.Hour
	sessionRenew = 5 * time.Minute

	markerPrefix = "session."
	cookiePrefix = "docked_session_"
)

func sessionCookieName(id string) string { return cookiePrefix + id }

func validSessionID(id string) bool {
	if len(id) != 32 {
		return false
	}
	return strings.Trim(id, "0123456789abcdef") == ""
}

// readClaims reads a token without checking its signature. Every caller either
// has just checked it or passes the token on to a check.
func readClaims(raw string) (*TokenClaims, bool) {
	claims := &TokenClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(raw, claims); err != nil ||
		claims.ExpiresAt == nil || !validSessionID(claims.ID) {
		return nil, false
	}
	return claims, true
}

// started is when the session of a token began. A session from an earlier
// release has only the time it was issued.
func (c *TokenClaims) started() time.Time {
	if c.SessionStart != 0 {
		return time.Unix(c.SessionStart, 0)
	}
	if c.IssuedAt != nil {
		return c.IssuedAt.Time
	}
	return time.Now()
}

// setSession writes the cookie with a token that is valid from now on.
func setSession(w http.ResponseWriter, claims TokenClaims, secure bool) (expires time.Time, err error) {
	now := time.Now()
	start := claims.started()
	expires = now.Add(sessionIdle)
	if last := start.Add(sessionMax); last.Before(expires) {
		expires = last
	}
	claims.SessionStart = start.Unix()
	claims.IssuedAt = jwt.NewNumericDate(now)
	claims.ExpiresAt = jwt.NewNumericDate(expires)
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(getSecret()))
	if err != nil {
		return time.Time{}, fmt.Errorf("sign session: %w", err)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName(claims.ID), Value: raw, Path: "/", Expires: expires,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
	extend(claims.ID, expires)
	return expires, nil
}

// StartCookieSession begins a session for a valid token and returns the marker
// for the page and the time the session ends. ok is false for a token without
// an id, which only releases before 3.0 made. Cookies of earlier sessions of
// the same user, and of ended ones, are removed.
func StartCookieSession(w http.ResponseWriter, r *http.Request, raw string) (marker string, expires time.Time, ok bool) {
	claims, ok := readClaims(raw)
	if !ok {
		return "", time.Time{}, false
	}
	secure := SecureRequest(r)
	for _, c := range r.Cookies() {
		if !strings.HasPrefix(c.Name, cookiePrefix) || c.Name == sessionCookieName(claims.ID) {
			continue
		}
		if old, ok := ownToken(c.Value); ok && (old.UserID == claims.UserID || old.ExpiresAt.Before(time.Now())) {
			EndCookieSession(w, c.Value, secure)
		}
	}
	expires, err := setSession(w, *claims, secure)
	if err != nil {
		return "", time.Time{}, false
	}
	RememberDevice(w, r, raw)
	return markerPrefix + claims.ID, expires, true
}

// ownToken reads a token this server signed, expired or not. Another Docked
// server on the same host has its own cookies, which stay.
func ownToken(raw string) (*TokenClaims, bool) {
	claims := &TokenClaims{}
	_, err := jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}), jwt.WithoutClaimsValidation(), jwt.WithStrictDecoding()).
		ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return []byte(getSecret()), nil })
	return claims, err == nil && claims.ExpiresAt != nil && validSessionID(claims.ID)
}

// SessionFrom returns the claims of the token StrictMiddleware accepted.
func SessionFrom(ctx context.Context) (*TokenClaims, bool) {
	claims := &TokenClaims{}
	_, _, err := jwt.NewParser().ParseUnverified(RawTokenFromContext(ctx), claims)
	return claims, err == nil && claims.UserID != 0
}

// HasSession reports whether a browser that was redirected here is signed in to
// an account. A redirect carries the session cookies, but no marker.
func HasSession(r *http.Request, database *sql.DB, user *db.UserRow) bool {
	for _, c := range r.Cookies() {
		if !strings.HasPrefix(c.Name, cookiePrefix) {
			continue
		}
		id, version, _, err := ValidateTokenWithVersion(c.Value, getSecret())
		if err != nil || id != user.ID || version != user.TokenVersion {
			continue
		}
		if revoked, err := db.IsTokenRevoked(r.Context(), database, c.Value); err == nil && !revoked {
			return true
		}
	}
	return false
}

type cookieTokenKey struct{}

// RenewCookieSession moves the end of the session a request used. Call it after
// the token is checked and before anything is written.
func RenewCookieSession(w http.ResponseWriter, r *http.Request) {
	raw, _ := r.Context().Value(cookieTokenKey{}).(string)
	if raw == "" {
		return
	}
	claims, ok := readClaims(raw)
	if !ok || (claims.SessionStart != 0 && claims.IssuedAt != nil && time.Since(claims.IssuedAt.Time) < sessionRenew) ||
		time.Since(claims.started()) >= sessionMax-time.Minute {
		return
	}
	if _, err := setSession(w, *claims, SecureRequest(r)); err != nil {
		slog.Warn("could not extend a session", "error", err.Error())
	}
}

// extended holds the current end of every session renewed since the start, for
// web sockets: a socket keeps the token it was opened with.
var (
	extendedMu sync.Mutex
	extended   = map[string]time.Time{}
)

func extend(id string, expires time.Time) {
	now := time.Now()
	extendedMu.Lock()
	defer extendedMu.Unlock()
	for k, t := range extended {
		if t.Before(now) {
			delete(extended, k)
		}
	}
	extended[id] = expires
}

func sessionEnd(id string) time.Time {
	extendedMu.Lock()
	defer extendedMu.Unlock()
	return extended[id]
}

// ValidateConnection checks the token of an open web socket. It stays valid
// while the session it belongs to is in use.
func ValidateConnection(raw, secret string) (userID, tokenVersion int64, err error) {
	userID, tokenVersion, _, err = ValidateTokenWithVersion(raw, secret)
	if errors.Is(err, jwt.ErrTokenExpired) {
		if claims, ok := ownToken(raw); ok && time.Now().Before(sessionEnd(claims.ID)) {
			return claims.UserID, claims.TokenVersion, nil
		}
	}
	return userID, tokenVersion, err
}

// EndCookieSession removes the cookie of a token.
func EndCookieSession(w http.ResponseWriter, raw string, secure bool) {
	if claims, ok := readClaims(raw); ok {
		http.SetCookie(w, &http.Cookie{
			Name: sessionCookieName(claims.ID), Path: "/", MaxAge: -1,
			HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
		})
	}
}

// TokenExpiry returns when a token stops working.
func TokenExpiry(raw string) (time.Time, bool) {
	claims, ok := readClaims(raw)
	if !ok {
		return time.Time{}, false
	}
	if end := sessionEnd(claims.ID); end.After(claims.ExpiresAt.Time) {
		return end, true
	}
	return claims.ExpiresAt.Time, true
}

type cookiesKey struct{}

// CookieSessions lets a request that presents a marker use the token in the
// matching cookie. It must run before anything that reads the Authorization
// header.
func CookieSessions(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "" {
			// A web socket sends its marker later, inside the connection.
			r = r.WithContext(context.WithValue(r.Context(), cookiesKey{}, r.Cookies()))
		} else if bearer, ok := bearerToken(r); ok && strings.HasPrefix(bearer, markerPrefix) {
			token := fromCookies(bearer, r.Cookies())
			r.Header.Set("Authorization", "Bearer "+token)
			if token != bearer {
				r = r.WithContext(context.WithValue(r.Context(), cookieTokenKey{}, token))
			}
		}
		next.ServeHTTP(w, withDevices(r))
	})
}

// ResolveSocketToken turns a marker sent over a web socket into its token.
// Any other value is returned unchanged.
func ResolveSocketToken(ctx context.Context, value string) string {
	if !strings.HasPrefix(value, markerPrefix) {
		return value
	}
	cookies, _ := ctx.Value(cookiesKey{}).([]*http.Cookie)
	return fromCookies(value, cookies)
}

// fromCookies returns the token a marker stands for, or the marker itself,
// which no token check accepts.
func fromCookies(marker string, cookies []*http.Cookie) string {
	id := strings.TrimPrefix(marker, markerPrefix)
	if !validSessionID(id) {
		return marker
	}
	for _, c := range cookies {
		if c.Name != sessionCookieName(id) {
			continue
		}
		if claims, ok := readClaims(c.Value); ok && claims.ID == id {
			return c.Value
		}
	}
	return marker
}
