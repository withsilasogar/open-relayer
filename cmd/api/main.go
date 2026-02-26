package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/rev/relayer/internal/config"
	"github.com/rev/relayer/internal/database"
	"github.com/rev/relayer/internal/handler"
	"github.com/rev/relayer/internal/middleware"
	"github.com/rev/relayer/internal/queue"
	"github.com/rev/relayer/internal/repository"
	"github.com/rev/relayer/internal/service"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Load config
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	// Setup logger
	logLevel := slog.LevelInfo
	if cfg.LogLevel == "debug" {
		logLevel = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel}))
	slog.SetDefault(logger)

	// Connect to databases
	db, err := database.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed to connect to postgres", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	rdb, err := database.NewRedis(ctx, cfg.RedisURL)
	if err != nil {
		logger.Error("failed to connect to redis", "error", err)
		os.Exit(1)
	}
	defer rdb.Close()

	// Initialize repositories
	tenantRepo := repository.NewTenantRepository(db)
	apiKeyRepo := repository.NewAPIKeyRepository(db)
	chainRepo := repository.NewChainRepository(db)
	walletRepo := repository.NewWalletRepository(db)
	txRepo := repository.NewTransactionRepository(db)
	usageRepo := repository.NewUsageRepository(db)
	webhookRepo := repository.NewWebhookRepository(db)

	// Initialize services
	q := queue.NewQueue(rdb)

	relayService := service.NewRelayService(txRepo, chainRepo, walletRepo, q, cfg.Security, logger)
	txService := service.NewTransactionService(txRepo)
	billingService := service.NewBillingService(tenantRepo, usageRepo, cfg.StripeSecretKey, cfg.StripePriceID, logger)
	webhookService := service.NewWebhookService(webhookRepo, logger)

	// Initialize handlers
	healthHandler := handler.NewHealthHandler(db, rdb)
	relayHandler := handler.NewRelayHandler(relayService)
	txHandler := handler.NewTransactionHandler(txService)
	webhookHandler := handler.NewWebhookHandler(webhookService)
	usageHandler := handler.NewUsageHandler(billingService)
	stripeHandler := handler.NewStripeWebhookHandler(billingService, cfg.StripeWebhookSecret, logger)

	// Initialize middleware
	auth := middleware.NewAuth(apiKeyRepo, tenantRepo, rdb, logger)
	rateLimiter := middleware.NewRateLimiter(rdb, cfg.Security)
	senderRateLimiter := middleware.NewSenderRateLimiter(rdb, cfg.Security)

	// Build router
	r := chi.NewRouter()

	// Global middleware
	r.Use(chimiddleware.RequestID)
	r.Use(middleware.Recovery(logger))
	r.Use(middleware.Logging(logger))
	r.Use(middleware.BodyLimit(cfg.Security.MaxRequestBodyBytes))

	// Public routes (no auth)
	r.Get("/v1/health", healthHandler.Health)
	r.Post("/stripe/webhook", stripeHandler.HandleWebhook)

	// Authenticated routes
	r.Group(func(r chi.Router) {
		r.Use(auth.Middleware)
		r.Use(rateLimiter.Middleware)
		r.Use(senderRateLimiter.Middleware)

		r.Post("/v1/relay", relayHandler.SubmitRelay)
		r.Get("/v1/transactions/{id}", txHandler.GetTransaction)
		r.Get("/v1/transactions", txHandler.ListTransactions)
		r.Post("/v1/webhooks", webhookHandler.CreateWebhook)
		r.Get("/v1/usage", usageHandler.GetUsage)
	})

	// Start server
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Graceful shutdown
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh

		logger.Info("shutting down API server")
		cancel()

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer shutdownCancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("server shutdown error", "error", err)
		}
	}()

	logger.Info("starting API server", "port", cfg.Port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("server error", "error", err)
		os.Exit(1)
	}
}
