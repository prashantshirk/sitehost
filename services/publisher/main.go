// SiteHost publisher (VM1): release storage + static serving fallback.
// In production nginx serves the same layout; this service maintains it.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prashantshirk/sitehost/internal/config"
	"github.com/prashantshirk/sitehost/internal/publisher"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	os.Setenv("SITEHOST_ROLE", "publisher")
	cfg, err := config.Load()
	if err != nil {
		logger.Error("config", "err", err)
		os.Exit(1)
	}
	service, err := publisher.New(cfg.PublisherRoot, cfg.Domain, cfg.PublisherHMACKey, logger)
	if err == nil {
		service.MapDir = cfg.PublisherMapDir
		service.ReloadCmd = cfg.NginxReloadCmd
	}
	if err != nil {
		logger.Error("publisher init", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	httpServer := &http.Server{
		Addr: cfg.PublisherAddr, Handler: service.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}()
	logger.Info("sitehost-publisher listening", "addr", cfg.PublisherAddr, "root", cfg.PublisherRoot, "domain", cfg.Domain)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("listen", "err", err)
		os.Exit(1)
	}
}
