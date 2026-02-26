package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/rev/relayer/internal/chain"
	"github.com/rev/relayer/internal/chain/evm"
	solanachain "github.com/rev/relayer/internal/chain/solana"
	"github.com/rev/relayer/internal/config"
	"github.com/rev/relayer/internal/database"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/queue"
	"github.com/rev/relayer/internal/repository"
	"github.com/rev/relayer/internal/service"
	"github.com/rev/relayer/internal/worker"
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
	chainRepo := repository.NewChainRepository(db)
	walletRepo := repository.NewWalletRepository(db)
	txRepo := repository.NewTransactionRepository(db)
	usageRepo := repository.NewUsageRepository(db)
	webhookRepo := repository.NewWebhookRepository(db)

	// Initialize services
	q := queue.NewQueue(rdb)
	walletSvc := service.NewWalletService(walletRepo, chainRepo, cfg.EncryptionKey, logger)
	billingService := service.NewBillingService(tenantRepo, usageRepo, cfg.StripeSecretKey, cfg.StripePriceID, logger)
	webhookService := service.NewWebhookService(webhookRepo, logger)

	// Initialize chain clients for all active chains
	chains, err := chainRepo.ListActive(ctx)
	if err != nil {
		logger.Error("failed to list active chains", "error", err)
		os.Exit(1)
	}

	chainClients := make(map[uuid.UUID]chain.ChainClient)
	nonceResetters := make(map[uuid.UUID]worker.NonceResetter)
	var queueNames []string

	for _, c := range chains {
		if c.RPCURL == "" {
			logger.Warn("chain has no RPC URL, skipping", "chain", c.Name)
			continue
		}

		var client chain.ChainClient
		switch c.ChainType {
		case models.ChainTypeEVM:
			evmRelayer, err := evm.NewRelayerWithConfig(ctx, c.RPCURL, rdb, logger.With("chain", c.Name), evm.RelayerConfig{
				SimulateBeforeSubmit: cfg.Security.SimulateBeforeSubmit,
				MaxGasLimit:          cfg.Security.MaxGasLimit,
				SpeedUpMaxMultiplier: cfg.Security.SpeedUpMaxMultiplier,
			})
			if err != nil {
				logger.Error("failed to create EVM relayer", "chain", c.Name, "error", err)
				continue
			}
			client = evmRelayer
			// Register the nonce manager as a resetter for this chain
			nonceResetters[c.ID] = evmRelayer.NonceManager()
		case models.ChainTypeSolana:
			client = solanachain.NewRelayer(c.RPCURL, logger.With("chain", c.Name))
		default:
			logger.Warn("unknown chain type", "chain", c.Name, "type", c.ChainType)
			continue
		}

		chainClients[c.ID] = client
		queueNames = append(queueNames, queue.QueueName(c.Name))
		logger.Info("chain client initialized", "chain", c.Name, "type", c.ChainType)
	}

	// Initialize workers
	txProcessor := worker.NewTxProcessor(txRepo, walletRepo, chainRepo, walletSvc, chainClients, q, logger)
	txConfirmer := worker.NewTxConfirmer(txRepo, usageRepo, chainRepo, webhookService, chainClients, cfg.Security, logger)
	txReaper := worker.NewTxReaper(txRepo, chainRepo, walletRepo, q, chainClients, nonceResetters, logger)
	usageReporter := worker.NewUsageReporter(billingService, logger)
	balanceMonitor := worker.NewBalanceMonitor(walletRepo, chainClients, logger)
	webhookSender := worker.NewWebhookSender(webhookRepo, logger)

	// Start dispatcher
	dispatcher := worker.NewDispatcher(q, txProcessor, queueNames, 3, logger)

	// Start all workers
	go dispatcher.Start(ctx)
	go txConfirmer.Start(ctx, 5*time.Second)
	go txReaper.Start(ctx, 60*time.Second)
	go usageReporter.Start(ctx, 30*time.Second)
	go balanceMonitor.Start(ctx, 5*time.Minute)
	go webhookSender.Start(ctx, 5*time.Second)

	logger.Info("worker started",
		"chains", len(chainClients),
		"queues", len(queueNames),
	)

	// Wait for shutdown signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	logger.Info("shutting down worker")
	cancel()

	// Close chain clients
	for _, client := range chainClients {
		client.Close()
	}

	// Give workers time to finish
	time.Sleep(2 * time.Second)
	logger.Info("worker shutdown complete")
}
