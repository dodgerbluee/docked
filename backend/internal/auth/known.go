package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/limit"
)

// A device that signed in to an account keeps a signed cookie that says so, and
// the server keeps a hash of the address. Neither lets anyone in; they only
// give the owner a limit of failed sign-ins that strangers cannot use up.
const (
	devicePrefix = "docked_device_"
	deviceAge    = 180 * 24 * time.Hour
)

func mac(parts ...any) string {
	h := hmac.New(sha256.New, []byte(getSecret()))
	fmt.Fprintf(h, "known-sign-in|%q", parts)
	return hex.EncodeToString(h.Sum(nil))
}

// deviceCookieName depends on the server's secret, so two servers on one host,
// which share cookies, do not overwrite each other.
func deviceCookieName(userID int64) string { return devicePrefix + mac("name", userID)[:16] }

type devicesKey struct{}

// withDevices keeps the device cookies of a request for SignIn.
func withDevices(r *http.Request) *http.Request {
	var found []*http.Cookie
	for _, c := range r.Cookies() {
		if strings.HasPrefix(c.Name, devicePrefix) {
			found = append(found, c)
		}
	}
	if found == nil {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), devicesKey{}, found))
}

// knownDevice returns the id of the requesting device if it signed in to this
// account before, or "". version is the token version of the account: a password
// change makes every device unknown, also one that held a stolen session.
func knownDevice(ctx context.Context, userID, version int64) string {
	cookies, _ := ctx.Value(devicesKey{}).([]*http.Cookie)
	if cookies == nil {
		return ""
	}
	name := deviceCookieName(userID)
	for _, c := range cookies {
		id, sum, ok := strings.Cut(c.Value, ".")
		if ok && c.Name == name && hmac.Equal([]byte(sum), []byte(mac("device", userID, version, id))) {
			return sum
		}
	}
	return ""
}

// RememberDevice marks the browser as one that signed in to the account of a
// valid token. The cookie follows from the session, so asking again gives the
// same one and not another set of attempts.
func RememberDevice(w http.ResponseWriter, r *http.Request, raw string) {
	claims, ok := readClaims(raw)
	if !ok || knownDevice(r.Context(), claims.UserID, claims.TokenVersion) != "" {
		return
	}
	id := mac("session", claims.ID)[:32]
	http.SetCookie(w, &http.Cookie{
		Name: deviceCookieName(claims.UserID), Value: id + "." + mac("device", claims.UserID, claims.TokenVersion, id), Path: "/",
		MaxAge: int(deviceAge.Seconds()), HttpOnly: true, Secure: SecureRequest(r), SameSite: http.SameSiteLaxMode,
	})
}

// addressHash includes the proxy the address was reported by, so inventing the
// owner's address elsewhere does not reach the owner's limit.
func addressHash(user *db.UserRow, c limit.Client) string {
	return mac("address", user.ID, user.TokenVersion, limit.Network(c.Address), limit.Network(c.Via))
}

func isKnownAddress(ctx context.Context, database *sql.DB, user *db.UserRow, c limit.Client) bool {
	if c.Address == "" {
		return false
	}
	ok, err := db.IsKnownAddress(ctx, database, user.ID, addressHash(user, c))
	if err != nil {
		slog.Warn("could not look up the addresses of an account", "error", err.Error())
	}
	return ok
}

// rememberAddress records where an account signed in from with its password.
func rememberAddress(ctx context.Context, database *sql.DB, user *db.UserRow) {
	c := limit.ClientFrom(ctx)
	if c.Address == "" {
		return
	}
	if err := db.RememberAddress(ctx, database, user.ID, addressHash(user, c)); err != nil {
		slog.Warn("could not record the address of a sign-in", "error", err.Error())
	}
}

// SecureRequest reports whether the browser reached the server over HTTPS.
func SecureRequest(r *http.Request) bool {
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		return p == "https"
	}
	return r.TLS != nil
}
