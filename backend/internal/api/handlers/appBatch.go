package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/appops"
)

type appEvent struct {
	Index int    `json:"index"`
	Event string `json:"event"`
	Data  string `json:"data"`
}

// RunAppBatch uses one authenticated, rate-limited request. Each line carries
// the original selection index so interleaved logs stay with the right task.
func RunAppBatch(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid := auth.UserIDFromContext(r.Context())
		if uid == 0 {
			runnerFail(w, 401, "Authentication required")
			return
		}
		var req struct {
			Action  string          `json:"action"`
			Targets []appops.Target `json:"targets"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || len(req.Targets) == 0 || len(req.Targets) > 500 ||
			(req.Action != "upgrade" && req.Action != "restart" && req.Action != "backup") {
			runnerFail(w, 400, "Invalid bulk action or selection (1–500 apps)")
			return
		}
		type identity struct {
			runner int64
			app    string
		}
		seen := map[identity]bool{}
		for _, target := range req.Targets {
			key := identity{target.RunnerID, target.App}
			if seen[key] || target.RunnerID <= 0 || !appops.ValidSegment(target.App) || !appops.ValidSegment(target.Operation) {
				runnerFail(w, 400, "Invalid or duplicate app")
				return
			}
			seen[key] = true
		}

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Time{})
		_ = rc.Flush()
		encoder := json.NewEncoder(w)
		var mu sync.Mutex
		emit := func(e appEvent) {
			mu.Lock()
			defer mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			if encoder.Encode(e) != nil || rc.Flush() != nil {
				cancel()
			}
		}
		// Bound open runner streams even on large installations.
		var workers sync.WaitGroup
		jobs := make(chan int)
		for range min(4, len(req.Targets)) {
			workers.Go(func() {
				for i := range jobs {
					appops.Run(ctx, database, uid, req.Targets[i], req.Action, func(event, data string) { emit(appEvent{i, event, data}) })
				}
			})
		}
		for i := range req.Targets {
			select {
			case jobs <- i:
			case <-ctx.Done():
				close(jobs)
				workers.Wait()
				return
			}
		}
		close(jobs)
		workers.Wait()
	}
}
