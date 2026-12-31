package handlers

import (
	"database/sql"
	"net/http"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/db"
)

// StartSession handles POST /auth/session: the web app hands over the token it
// just received, and gets it back as an HttpOnly cookie plus a marker that
// names the cookie. auth.StrictMiddleware has already checked the token.
func StartSession() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		marker, expires, ok := auth.StartCookieSession(w, auth.RawTokenFromContext(r.Context()), requestProtocol(r) == "https")
		if !ok {
			runnerFail(w, http.StatusBadRequest, "This session is too old. Sign in again.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		runnerOK(w, http.StatusOK, map[string]any{"session": marker, "expiresAt": expires.UTC()})
	}
}

// EndSession handles DELETE /auth/session: it revokes the token and removes
// its cookie.
func EndSession(database *sql.DB, jwtSecret string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := auth.RawTokenFromContext(r.Context())
		userID, exp, err := auth.ValidateTokenClaims(raw, jwtSecret)
		if err == nil {
			err = db.RevokeToken(r.Context(), database, raw, userID, exp)
		}
		auth.EndCookieSession(w, raw, requestProtocol(r) == "https")
		if err != nil {
			runnerFail(w, http.StatusInternalServerError, "The session could not be ended on the server")
			return
		}
		runnerOK(w, http.StatusOK, map[string]any{"message": "Signed out"})
	}
}
