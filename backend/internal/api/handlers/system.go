package handlers

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/dockedapp/backend/internal/buildinfo"
	"github.com/dockedapp/backend/internal/config"
)

// processStart backs the debug health endpoint's uptime counter.
var processStart = time.Now()

// Health serves GET /api/health. Node's handler returned {status:"ok"} and
// responseFormatter wrapped it; the client-visible body is exactly this.
func Health() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		runnerOK(w, http.StatusOK, map[string]any{"status": "ok"})
	}
}

// Healthz serves GET /healthz: 200 when the database answers, 503 when not.
func Healthz(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		var one int
		if err := database.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"unavailable"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}
}

// Version serves GET /api/version: the released number this server was built
// with, or "dev" for a local build.
func Version(cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info := buildinfo.Current(cfg.Edge.NodeEnv)
		runnerOK(w, http.StatusOK, map[string]any{
			"version":     info.Version,
			"environment": info.Environment,
			"isDevBuild":  info.IsDevBuild,
		})
	}
}
