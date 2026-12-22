package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dermlog/internal/api"
	"dermlog/internal/auth"
	"dermlog/internal/config"
	"dermlog/internal/db"
	"dermlog/internal/health"
	"dermlog/internal/photos"
	"dermlog/internal/store"
	"dermlog/internal/weather"
	"dermlog/internal/web"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "err", err)
		os.Exit(1)
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		slog.Error("open database", "err", err)
		os.Exit(1)
	}

	st := store.New(database.SQL)
	if err := st.PruneExpiredSessions(context.Background()); err != nil {
		slog.Warn("prune expired sessions", "err", err)
	}

	photoStore, err := photos.NewStorage(cfg.UploadsDir, cfg.PhotoEncryptionKey)
	if err != nil {
		slog.Error("init photo storage", "err", err)
		_ = database.Close()
		os.Exit(1)
	}

	oauthSvc := auth.NewOAuthService(cfg)
	weatherClient := weather.NewClient("", "")
	healthClient := health.NewClient("")

	webFS, err := web.Assets(cfg.WebDir)
	if err != nil {
		slog.Error("init web assets", "err", err)
		_ = database.Close()
		os.Exit(1)
	}

	handler := api.NewServer(cfg, database, st, photoStore, oauthSvc, weatherClient, healthClient, webFS)
	addr := fmt.Sprintf(":%d", cfg.Port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("DermLog server listening",
			"addr", addr,
			"base_url", cfg.BaseURL,
			"data_dir", cfg.DataDir,
			"google_oauth", oauthSvc.Enabled(),
			"dev_auth", cfg.DevAuthEnabled,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("http shutdown error", "err", err)
	}
	if err := database.Close(); err != nil {
		slog.Error("database close error", "err", err)
	}
	slog.Info("shutdown complete")
}
