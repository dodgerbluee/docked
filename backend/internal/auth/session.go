package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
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
// API clients are not affected: a token in the Authorization header works as before.
const (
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

// tokenID reads the id and expiry of a token without checking its signature.
// Every caller either has just checked it or passes the token on to a check.
func tokenID(raw string) (id string, expires time.Time, ok bool) {
	claims := &jwt.RegisteredClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(raw, claims); err != nil ||
		claims.ExpiresAt == nil || !validSessionID(claims.ID) {
		return "", time.Time{}, false
	}
	return claims.ID, claims.ExpiresAt.Time, true
}

// StartCookieSession puts a valid token into its cookie and returns the marker
// for the page and the time the session ends. ok is false for a token without
// an id, which only releases before 3.0 made.
func StartCookieSession(w http.ResponseWriter, raw string, secure bool) (marker string, expires time.Time, ok bool) {
	id, expires, ok := tokenID(raw)
	if !ok {
		return "", time.Time{}, false
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName(id), Value: raw, Path: "/", Expires: expires,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
	return markerPrefix + id, expires, true
}

// EndCookieSession removes the cookie of a token.
func EndCookieSession(w http.ResponseWriter, raw string, secure bool) {
	if id, _, ok := tokenID(raw); ok {
		http.SetCookie(w, &http.Cookie{
			Name: sessionCookieName(id), Path: "/", MaxAge: -1,
			HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
		})
	}
}

// TokenExpiry returns when a token stops working.
func TokenExpiry(raw string) (time.Time, bool) {
	_, expires, ok := tokenID(raw)
	return expires, ok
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
			r.Header.Set("Authorization", "Bearer "+fromCookies(bearer, r.Cookies()))
		}
		next.ServeHTTP(w, r)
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
		if got, _, ok := tokenID(c.Value); ok && got == id {
			return c.Value
		}
	}
	return marker
}
