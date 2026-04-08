package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/api"
	"github.com/jellyflix/jellyflix-backend-go/internal/authstore"
	"github.com/jellyflix/jellyflix-backend-go/internal/branding"
	"github.com/jellyflix/jellyflix-backend-go/internal/catalog"
	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/librarydb"
	"github.com/jellyflix/jellyflix-backend-go/internal/nativeauth"
	"github.com/jellyflix/jellyflix-backend-go/internal/playback"
	"github.com/jellyflix/jellyflix-backend-go/internal/sessionstate"
	"github.com/jellyflix/jellyflix-backend-go/internal/userstate"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	brandingProvider, err := branding.Load(cfg.BrandingConfigPath)
	if err != nil {
		logger.Warn("failed to parse branding config, continuing with defaults", "path", cfg.BrandingConfigPath, "error", err)
	}

	libraryStore, err := librarydb.Open(cfg.LibraryDBPath, cfg.RuntimeMoviesRoot, cfg.RuntimeSeriesRoot)
	if err != nil {
		logger.Error("failed to open library db", "path", cfg.LibraryDBPath, "error", err)
		os.Exit(1)
	}
	defer libraryStore.Close()

	authStore, err := authstore.Open(cfg.AuthDBPath)
	if err != nil {
		logger.Error("failed to open auth db", "path", cfg.AuthDBPath, "error", err)
		os.Exit(1)
	}
	if authStore != nil {
		defer authStore.Close()
	}

	userStateStore, err := userstate.Open(cfg.AuthDBPath)
	if err != nil {
		logger.Error("failed to open user state db", "path", cfg.AuthDBPath, "error", err)
		os.Exit(1)
	}
	if userStateStore != nil {
		defer userStateStore.Close()
	}

	catalogReader := catalog.New(cfg.LibraryDBPath)

	playbackResolver := playback.NewResolver(libraryStore)
	playbackProbe := playback.NewFFProbe(cfg.FFprobePath, cfg.FFprobeTimeout)
	playbackService := playback.New(playbackResolver, playbackProbe, cfg.RuntimeMoviesRoot, cfg.RuntimeSeriesRoot)
	nativeAuthService := nativeauth.New(cfg.NativeAuthTokenKey, cfg.NativeAuthTokenTTL)
	sessionStore := sessionstate.New()

	server := api.New(
		cfg,
		logger.With("component", "jellyflix-backend-go"),
		brandingProvider,
		libraryStore,
		catalogReader,
		authStore,
		nativeAuthService,
		userStateStore,
		sessionStore,
		playbackService,
	)

	httpServer := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: server.Handler(),
		// Direct-play responses can legitimately stay open for a long time, so
		// keep read-side limits tight without imposing a global write deadline.
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	go func() {
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				removed := sessionStore.PruneInactive(time.Now().UTC().Add(-24 * time.Hour))
				if removed > 0 {
					logger.Info("pruned inactive sessions", "removed", removed)
				}
			}
		}
	}()

	logger.Info(
		"jellyflix-backend-go starting",
		"listen_addr", cfg.ListenAddr,
		"library_db", cfg.LibraryDBPath,
		"branding_config", cfg.BrandingConfigPath,
		"auth_db", cfg.AuthDBPath,
		"ffprobe_path", cfg.FFprobePath,
		"server_id", cfg.ServerID,
		"native_auth_enabled", nativeAuthService != nil,
	)

	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("jellyflix-backend-go stopped with error", "error", err)
		os.Exit(1)
	}
}
