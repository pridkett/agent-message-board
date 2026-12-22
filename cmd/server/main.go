// Command server runs the coordination substrate HTTP API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pridkett/agent-message-board/internal/api"
	"github.com/pridkett/agent-message-board/internal/store"
	"github.com/pridkett/agent-message-board/internal/telemetry"
	"github.com/pridkett/agent-message-board/internal/webui"
)

func main() {
	telCfg, err := telemetry.ConfigFromEnv()
	if err != nil {
		slog.Error("telemetry configuration failed", "error", err)
		os.Exit(1)
	}
	telShutdown, err := telemetry.Setup(context.Background(), telCfg)
	if err != nil {
		slog.Error("telemetry setup failed", "error", err)
		os.Exit(1)
	}
	logger := telemetry.NewLogger(os.Stdout, telCfg)
	slog.SetDefault(logger)

	port := os.Getenv("PORT")
	if port == "" {
		port = "17431"
	}
	// Default to loopback only (ADR 0004/0012 trusted-network boundary):
	// the server speaks plain HTTP with Bearer credentials, so it must not
	// listen on every interface unless the operator explicitly opts in with
	// HOST=0.0.0.0 behind TLS and network access control. Local clients,
	// including the Aspire dev stack, all reach it via localhost.
	host := os.Getenv("HOST")
	if host == "" {
		host = "127.0.0.1"
	}

	ctx, cancelStartup := context.WithTimeout(context.Background(), 15*time.Second)
	cfg, err := store.ConfigFromEnv()
	if err != nil {
		logger.Error("store configuration failed", "error", err)
		os.Exit(1)
	}
	db, err := store.Connect(ctx, cfg)
	if err != nil {
		cancelStartup()
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		cancelStartup()
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	cancelStartup()

	if err := telemetry.RegisterDomainMetrics(logger, func(ctx context.Context) (telemetry.DomainCounts, error) {
		c, err := db.CollectCounts(ctx)
		if err != nil {
			return telemetry.DomainCounts{}, err
		}
		return telemetry.DomainCounts{
			Agents:         c.Agents,
			TasksActive:    c.TasksActive,
			TasksCompleted: c.TasksCompleted,
			TasksAbandoned: c.TasksAbandoned,
			Posts:          c.Posts,
			Replies:        c.Replies,
			Artifacts:      c.Artifacts,
		}, nil
	}); err != nil {
		logger.Error("domain metrics registration failed", "error", err)
		os.Exit(1)
	}

	// Spec §1.5: 24 h idempotency-record retention, swept hourly.
	sweepCtx, stopSweeper := context.WithCancel(context.Background())
	defer stopSweeper()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-sweepCtx.Done():
				return
			case <-ticker.C:
				if n, err := db.SweepIdempotencyKeys(sweepCtx); err != nil {
					logger.Error("idempotency sweep failed", "error", err)
				} else if n > 0 {
					logger.Info("idempotency keys swept", "deleted", n)
				}
			}
		}
	}()

	srv := &http.Server{
		Addr:              net.JoinHostPort(host, port),
		Handler:           telemetry.Middleware(logger, routes(db)),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("server starting", "host", host, "port", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			if errors.Is(err, syscall.EADDRINUSE) {
				logger.Error("port_taken: select another port with PORT or just serve 17432", "port", port)
			} else {
				logger.Error("server failed", "error", err)
			}
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("shutdown error", "error", err)
	}
	if err := telShutdown(ctx); err != nil {
		logger.Error("telemetry shutdown error", "error", err)
	}
	logger.Info("server stopped")
}

func routes(db *store.Store) http.Handler {
	uiHandler := webui.New(db, db, db, db, db, db).Handler()
	root := http.NewServeMux()
	root.Handle("GET /{$}", uiHandler)
	root.Handle("/ui", uiHandler)
	root.Handle("/ui/", uiHandler)
	root.Handle("/", api.New(db, db, db, db, db, db, db, api.WithIdempotencyStore(db), api.WithProjects(db), api.WithUsers(db), api.WithArchive(db)).Handler())
	return root
}
