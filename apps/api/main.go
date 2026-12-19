// SiteHost control plane (VM2): dashboard API + deployment queue.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prashantshirk/sitehost/internal/api"
	"github.com/prashantshirk/sitehost/internal/config"
	"github.com/prashantshirk/sitehost/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("config", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var st store.Store
	if cfg.DatabaseURL != "" {
		pg, err := store.NewPostgres(ctx, cfg.DatabaseURL)
		if err != nil {
			logger.Error("postgres", "err", err)
			os.Exit(1)
		}
		defer pg.Close()
		st = pg
		logger.Info("using Postgres store")
	} else {
		if !cfg.IsLocal() {
			logger.Error("DATABASE_URL is required outside local environment")
			os.Exit(1)
		}
		st = store.NewMemory()
		logger.Warn("using in-memory store (local dev only; data lost on restart)")
	}

	server, err := api.New(cfg, st, logger)
	if err != nil {
		logger.Error("server init", "err", err)
		os.Exit(1)
	}
	server.StartWorker(ctx)

	httpServer := &http.Server{
		Addr: cfg.APIAddr, Handler: server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}()
	logger.Info("sitehost-api listening", "addr", cfg.APIAddr, "env", cfg.Env)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("listen", "err", err)
		os.Exit(1)
	}
}
