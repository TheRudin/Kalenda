package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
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
	tmpDir, err := os.MkdirTemp("", "kalenda-openapi-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmpDir)

	cfg := config.Config{
		DBPath:        filepath.Join(tmpDir, "spec.db"),
		ImageCacheDir: filepath.Join(tmpDir, "img"),
		TranscodeDir:  filepath.Join(tmpDir, "hls"),
		JWTSecret:     "openapi-export-secret",
		HWAccel:       "vaapi",
	}

	store, err := db.Open(context.Background(), cfg.DBPath)
	if err != nil {
		panic(err)
	}
	defer store.Close()

	trans := transcode.NewManager(cfg.TranscodeDir, transcode.HWAccelVAAPI, "/dev/dri/renderD128", 30*time.Second, slog.Default())
	defer trans.Close()

	srv := api.NewServer(
		cfg,
		store,
		auth.NewService(cfg.JWTSecret),
		scanner.New(store, nil, nil, cfg.ImageCacheDir, 1, false, slog.Default()),
		metadata.NewScraper("", cfg.ImageCacheDir, store, slog.Default()),
		trans,
		webhook.NewDispatcher(store, slog.Default()),
		slog.Default(),
	)

	specBytes, err := json.MarshalIndent(srv.API.OpenAPI(), "", "  ")
	if err != nil {
		panic(err)
	}

	if len(os.Args) > 1 {
		outPath := os.Args[1]
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(outPath, specBytes, 0o644); err != nil {
			panic(err)
		}
		fmt.Printf("Wrote OpenAPI 3.1 spec to %s\n", outPath)
		return
	}
	_, _ = os.Stdout.Write(specBytes)
}
