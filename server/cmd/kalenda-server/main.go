package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/api"
	"github.com/TheRudin/Kalenda/server/internal/auth"
	"github.com/TheRudin/Kalenda/server/internal/config"
	"github.com/TheRudin/Kalenda/server/internal/db"
	"github.com/TheRudin/Kalenda/server/internal/metadata"
	"github.com/TheRudin/Kalenda/server/internal/scanner"
	"github.com/TheRudin/Kalenda/server/internal/transcode"
	"github.com/TheRudin/Kalenda/server/internal/webhook"
)

func main() {
	cfg := config.Load()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(cfg.LogLevel),
	}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		logger.Error("failed to initialize sqlite database", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	authSvc := auth.NewService(cfg.JWTSecret)
	scraper := metadata.NewScraper(cfg.TMDBAPIKey, cfg.ImageCacheDir, store, logger)
	scan := scanner.New(store, scraper, cfg.MediaDirs, cfg.ImageCacheDir, cfg.ScanWorkers, cfg.EnableTrickplay, logger)
	trans := transcode.NewManager(cfg.TranscodeDir, transcode.HWAccelMode(cfg.HWAccel), cfg.VAAPIDevice, 30*time.Second, logger)
	defer trans.Close()
	hooks := webhook.NewDispatcher(store, logger)

	srv := api.NewServer(cfg, store, authSvc, scan, scraper, trans, hooks, logger)
	if err := srv.SeedAdmin(ctx); err != nil {
		logger.Error("failed to seed admin account", "err", err)
		os.Exit(1)
	}
	debug.FreeOSMemory()

	// Background initial media scan + automatic metadata/cover enrichment + fsnotify live watcher
	go func() {
		stats, err := scan.ScanAll(ctx)
		if err != nil {
			logger.Warn("initial scan error", "err", err)
		} else {
			logger.Info("initial media scan complete", "scanned", stats.Scanned, "skipped", stats.Skipped, "subtitles", stats.Subtitles)
		}
		enriched, failed := scraper.EnrichMissing(ctx)
		if enriched > 0 || failed > 0 {
			logger.Info("automatic metadata & cover enrichment complete", "enriched", enriched, "failed", failed)
		}
		if err := scan.Watch(ctx); err != nil && ctx.Err() == nil {
			logger.Warn("filesystem watcher exited", "err", err)
		}
	}()

	// Automated daily online SQLite backup
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if dest, err := store.Backup(ctx, cfg.BackupDir); err != nil {
					logger.Warn("scheduled backup failed", "err", err)
				} else {
					logger.Info("scheduled sqlite backup created", "path", dest)
				}
			}
		}
	}()

	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("kalenda-server listening", "addr", cfg.ListenAddr, "hw_accel", trans.EffectiveHWAccel(), "transcode_dir", cfg.TranscodeDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down kalenda-server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}

func parseLogLevel(lvl string) slog.Level {
	switch lvl {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
