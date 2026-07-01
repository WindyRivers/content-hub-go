// Command server is the ContentHub API entrypoint. It loads config, wires the
// dependency graph (DB, Redis, repositories, services, handlers), starts the
// background counter-sync job, and runs the HTTP server with graceful shutdown.
//
//	@title            ContentHub API
//	@version          1.0
//	@description       A lightweight Zhihu/Xiaohongshu-style content platform: users, posts, likes, comments and follows, backed by MySQL + Redis.
//	@BasePath         /api/v1
//	@securityDefinitions.apikey  BearerAuth
//	@in               header
//	@name             Authorization
//	@description       Type "Bearer" followed by a space and the JWT access token.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/WindyRivers/content-hub-go/internal/cache"
	"github.com/WindyRivers/content-hub-go/internal/config"
	"github.com/WindyRivers/content-hub-go/internal/handler"
	"github.com/WindyRivers/content-hub-go/internal/repository"
	"github.com/WindyRivers/content-hub-go/internal/router"
	"github.com/WindyRivers/content-hub-go/internal/service"
	"github.com/WindyRivers/content-hub-go/pkg/jwt"
	"github.com/WindyRivers/content-hub-go/pkg/logger"
	"github.com/WindyRivers/content-hub-go/pkg/ratelimit"
	"go.uber.org/zap"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := logger.Init(cfg.App.Env, cfg.App.LogLevel); err != nil {
		return fmt.Errorf("init logger: %w", err)
	}
	defer logger.Sync()

	// ---- Infrastructure ----
	db, err := repository.NewDB(cfg)
	if err != nil {
		return fmt.Errorf("connect mysql: %w", err)
	}
	if err := repository.AutoMigrate(db); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	logger.L().Info("database connected and migrated")

	rdb, err := cache.NewClient(cfg)
	if err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	logger.L().Info("redis connected")

	// ---- Repositories ----
	userRepo := repository.NewUserRepository(db)
	followRepo := repository.NewFollowRepository(db)
	postRepo := repository.NewPostRepository(db)
	likeRepo := repository.NewLikeRepository(db)
	commentRepo := repository.NewCommentRepository(db)

	// ---- Cache helpers ----
	postCache := cache.NewPostCache(rdb)
	counters := cache.NewCounterCache(rdb)

	// ---- Services ----
	jwtMgr := jwt.NewManager(cfg.JWT.Secret, cfg.JWT.AccessTokenTTL, cfg.JWT.RefreshTokenTTL, cfg.JWT.Issuer)
	userSvc := service.NewUserService(userRepo, followRepo, jwtMgr)
	postSvc := service.NewPostService(postRepo, userRepo, followRepo, likeRepo, postCache, counters)
	interactionSvc := service.NewInteractionService(postRepo, likeRepo, commentRepo, userRepo, counters)

	// ---- Background counter sync ----
	syncJob := service.NewCounterSyncJob(postRepo, counters, 10*time.Second)
	jobCtx, cancelJob := context.WithCancel(context.Background())
	go syncJob.Run(jobCtx)

	// ---- Rate limiters ----
	// Login: 5-burst, refilling 1 token/sec per IP.
	loginLimiter := ratelimit.New(rdb, 5, 1)
	// Post creation: 10-burst, refilling 1 token / 2s per user.
	postLimiter := ratelimit.New(rdb, 10, 0.5)

	// ---- Handlers + router ----
	handlers := router.Handlers{
		User:        handler.NewUserHandler(userSvc),
		Post:        handler.NewPostHandler(postSvc),
		Interaction: handler.NewInteractionHandler(interactionSvc),
		Health:      handler.NewHealthHandler(db, rdb),
	}
	engine := router.New(handlers, router.Deps{
		Config:       cfg,
		JWT:          jwtMgr,
		LoginLimiter: loginLimiter,
		PostLimiter:  postLimiter,
	})

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.App.Port),
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// ---- Run with graceful shutdown ----
	serverErr := make(chan error, 1)
	go func() {
		logger.L().Info("http server listening", zap.Int("port", cfg.App.Port))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		cancelJob()
		return fmt.Errorf("server error: %w", err)
	case sig := <-quit:
		logger.L().Info("shutdown signal received", zap.String("signal", sig.String()))
	}

	// Drain in-flight requests, then stop the sync job (which does a final flush).
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.L().Error("graceful shutdown failed", zap.Error(err))
	}
	cancelJob()
	time.Sleep(200 * time.Millisecond) // allow the final flush to complete
	logger.L().Info("server stopped")
	return nil
}
