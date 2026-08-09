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
		port = "8080"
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

	uiHandler := webui.New(db, db, db, db, db, db).Handler()
	root := http.NewServeMux()
	root.Handle("/ui", uiHandler)
	root.Handle("/ui/", uiHandler)
	root.Handle("/", api.New(db, db, db, db, db, db, db).Handler())

	srv := &http.Server{
		Addr:              net.JoinHostPort("", port),
		Handler:           requestLogger(logger, root),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("server starting", "port", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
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

func requestLogger(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		logger.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
