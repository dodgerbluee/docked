package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dockedapp/backend/internal/api"
	"github.com/dockedapp/backend/internal/api/handlers"
	"github.com/dockedapp/backend/internal/buildinfo"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/events"
	"github.com/dockedapp/backend/internal/imagesync"
	"github.com/dockedapp/backend/internal/oauth"
	"github.com/dockedapp/backend/internal/runner"
	"github.com/dockedapp/backend/internal/scheduler"
)

func main() {
	cfg := config.Load()
	if len(os.Args) > 1 {
		os.Exit(runCommand(cfg, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}

	logLevel := slog.LevelInfo
	if cfg.Debug {
		logLevel = slog.LevelDebug
	}
	var output io.Writer = os.Stdout
	appLog, logErr := openAppLog(os.Getenv("LOGS_DIR"))
	if logErr == nil {
		defer func() { appLog.Close() }()
		output = io.MultiWriter(os.Stdout, appLog)
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: logLevel})))

	slog.Info("starting Docked", "version", buildinfo.Version())
	if logErr != nil {
		slog.Warn("application log file unavailable", "error", logErr)
	}
	if cfg.Debug {
		slog.Debug("debug logging enabled")
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		slog.Error("failed to open database", "path", cfg.DBPath, "error", err)
		os.Exit(1)
	}
	defer database.Close()

	// The schema is brought up to date before the listener opens, so an open
	// port means the database is ready.
	if err := prepareDatabase(context.Background(), database, cfg.DBPath); err != nil {
		slog.Error("failed to prepare the database", "path", cfg.DBPath, "error", err)
		os.Exit(1)
	}

	if err := oauth.PrepareLinks(context.Background(), database, cfg.OAuth); err != nil {
		slog.Error("could not check the accounts connected to single sign-on", "error", err)
	}

	// Event hub shared by subscription resolvers, the Node bridge, and the
	// container-sync service.
	hub := events.NewHub()
	syncSvc := imagesync.NewService(database, hub)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Batch scheduler (docker-hub-pull) runs alongside the HTTP server.
	go scheduler.New(syncSvc).Start(ctx)

	// Runner version poller (dockhand release badge + docker status), the Go
	// twin of Node's runnerVersionPoller. Heartbeat URL changes reset its
	// per-runner backoff in-process via the shared instance.
	versionPoller := runner.NewVersionPoller(database)
	go versionPoller.Start(ctx)

	// Enrollment token housekeeping (DB cleanup + in-memory sweep), the Go
	// twin of Node runnerController's startup cleanup + 30-minute interval.
	go handlers.StartEnrollmentMaintenance(ctx, database)

	// OAuth state housekeeping: the Go twin of Node server.js's
	// cleanExpiredOAuthStates (once at startup, then hourly).
	go func() {
		sweep := func() {
			if n, err := db.CleanExpiredOAuthStates(ctx, database); err != nil {
				slog.Error("failed to clean expired oauth states", "error", err)
			} else if n > 0 {
				slog.Info("cleaned expired oauth states", "count", n)
			}
			if _, err := db.CleanExpiredPendingLinks(ctx, database); err != nil {
				slog.Error("failed to clean expired connections", "error", err)
			}
		}
		sweep()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sweep()
			}
		}
	}()

	// Mark intent executions interrupted by a restart as failed (Node's
	// cleanupStaleIntentExecutions in BatchManager.start). Runs before the
	// evaluator starts so stale rows never shadow fresh executions, and keeps
	// running on a timer: a run whose terminal write failed (or whose
	// goroutine died) otherwise left its row reading 'running' until the next
	// process start.
	sweepStaleIntentExecutions(ctx, database)
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sweepStaleIntentExecutions(ctx, database)
			}
		}
	}()

	// Intent evaluator: 60s scheduled sweep + immediate-intent hook (wired
	// into syncSvc by NewServer). Node's evaluator is opted out while Go owns it.
	apiServer := api.NewServer(cfg, database, hub, syncSvc, versionPoller)
	go apiServer.Intents.Start(ctx)

	srv := &http.Server{
		Addr:         cfg.Addr,
		Handler:      apiServer.Handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
	slog.Info("server listening", "addr", cfg.Addr)
	// The upgrade worked, so older copies of the database can go.
	db.PruneBackups(cfg.DBPath)
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	slog.Info("shutting down server")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("forced shutdown", "error", err)
	}

	// HTTP is closed, so no new upgrade can start. Give the ones already
	// running a bounded window to finish: an upgrade removes a container and
	// recreates it, and exiting between the two is what leaves the container
	// gone with nothing to restart.
	settle, cancelSettle := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancelSettle()
	settled := make(chan struct{})
	go func() {
		apiServer.Intents.Wait()
		apiServer.WaitUpgrade()
		close(settled)
	}()
	select {
	case <-settled:
		slog.Info("in-flight upgrade work settled")
	case <-settle.Done():
		// A pipeline is allowed far longer than this window, so timing out here
		// does not mean the work finished - it means it is still mid-flight,
		// possibly between a container removal and its recreate. Cancelling the
		// background parent makes each one abort at its next checkpoint and run
		// its rollback on a detached context, and that rollback needs the DB
		// still open. So cancel, then give the rescue its own bounded window
		// before the database closes.
		slog.Warn("shutdown settle window expired; cancelling in-flight background work")
		apiServer.CancelBackground()
		rescue, cancelRescue := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancelRescue()
		select {
		case <-settled:
			slog.Info("cancelled background work rolled back and settled")
		case <-rescue.Done():
			slog.Error("background work still running at exit; stale-run reapers will finalise it")
		}
	}

	// HTTP is closed and the background work has settled, so the auxiliary
	// pools this server opened have no more users. Release them before the
	// main database handle goes away.
	apiServer.Close()
}

// sweepStaleIntentExecutions marks intent executions that stopped reporting as
// failed, so a run that died without writing its outcome does not stay
// 'running' forever and block the intent behind its in-progress guard.
func sweepStaleIntentExecutions(ctx context.Context, database *sql.DB) {
	n, err := db.CleanupStaleIntentExecutions(ctx, database, db.IntentExecutionStaleSeconds)
	if err != nil {
		slog.Error("failed to clean up stale intent executions", "error", err)
		return
	}
	if n > 0 {
		slog.Info("marked interrupted intent executions as failed", "count", n)
	}
}
