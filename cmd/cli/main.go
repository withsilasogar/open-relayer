package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/google/uuid"
	"github.com/rev/relayer/internal/config"
	"github.com/rev/relayer/internal/database"
	"github.com/rev/relayer/internal/repository"
	"github.com/rev/relayer/internal/service"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	db, err := database.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "database error: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	tenantRepo := repository.NewTenantRepository(db)
	apiKeyRepo := repository.NewAPIKeyRepository(db)
	chainRepo := repository.NewChainRepository(db)
	walletRepo := repository.NewWalletRepository(db)

	tenantSvc := service.NewTenantService(tenantRepo, apiKeyRepo, logger)
	walletSvc := service.NewWalletService(walletRepo, chainRepo, cfg.EncryptionKey, logger)

	switch os.Args[1] {
	case "create-tenant":
		if len(os.Args) < 4 {
			fmt.Fprintf(os.Stderr, "Usage: cli create-tenant <name> <email>\n")
			os.Exit(1)
		}
		name := os.Args[2]
		email := os.Args[3]

		tenant, rawKey, err := tenantSvc.CreateTenant(ctx, name, email)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Tenant created:\n")
		fmt.Printf("  ID:    %s\n", tenant.ID)
		fmt.Printf("  Name:  %s\n", tenant.Name)
		fmt.Printf("  Email: %s\n", tenant.Email)
		fmt.Printf("\nAPI Key (save this, it won't be shown again):\n")
		fmt.Printf("  %s\n", rawKey)

	case "create-api-key":
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: cli create-api-key <tenant-id> [label]\n")
			os.Exit(1)
		}
		tenantID := os.Args[2]
		label := "default"
		if len(os.Args) > 3 {
			label = os.Args[3]
		}

		tenant, err := tenantRepo.GetByEmail(ctx, tenantID)
		if err != nil {
			// Try by ID
			id, parseErr := parseUUID(tenantID)
			if parseErr != nil {
				fmt.Fprintf(os.Stderr, "invalid tenant: %v\n", err)
				os.Exit(1)
			}
			tenant, err = tenantRepo.GetByID(ctx, id)
			if err != nil {
				fmt.Fprintf(os.Stderr, "tenant not found: %v\n", err)
				os.Exit(1)
			}
		}

		rawKey, err := tenantSvc.CreateAPIKey(ctx, tenant.ID, label)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("API Key created for tenant %s:\n", tenant.Name)
		fmt.Printf("  %s\n", rawKey)

	case "create-wallet":
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: cli create-wallet <chain-id>\n")
			fmt.Fprintf(os.Stderr, "  chain-id: numeric chain ID (e.g., 1 for Ethereum, 137 for Polygon)\n")
			os.Exit(1)
		}

		chainIDStr := os.Args[2]
		var chainID int64
		if _, err := fmt.Sscanf(chainIDStr, "%d", &chainID); err != nil {
			fmt.Fprintf(os.Stderr, "invalid chain-id: %v\n", err)
			os.Exit(1)
		}

		chain, err := chainRepo.GetByChainID(ctx, chainID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "chain not found: %v\n", err)
			os.Exit(1)
		}

		wallet, err := walletSvc.CreateEVMWallet(ctx, chain.ID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Wallet created:\n")
		fmt.Printf("  ID:      %s\n", wallet.ID)
		fmt.Printf("  Chain:   %s (ID: %d)\n", chain.DisplayName, chain.ChainID)
		fmt.Printf("  Address: %s\n", wallet.Address)
		fmt.Printf("\nFund this address with %s to start relaying transactions.\n", chain.NativeCurrency)

	case "create-subscription":
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: cli create-subscription <tenant-id>\n")
			os.Exit(1)
		}

		id, err := parseUUID(os.Args[2])
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid tenant-id: %v\n", err)
			os.Exit(1)
		}

		billingService := service.NewBillingService(tenantRepo, repository.NewUsageRepository(db), cfg.StripeSecretKey, cfg.StripePriceID, logger)
		if err := billingService.CreateSubscription(ctx, id); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Stripe subscription created for tenant %s\n", id)

	case "list-chains":
		chains, err := chainRepo.ListActive(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Active chains:\n")
		for _, c := range chains {
			rpcStatus := "no RPC"
			if c.RPCURL != "" {
				rpcStatus = "configured"
			}
			fmt.Printf("  %s (chain_id: %d, type: %s, %s)\n", c.DisplayName, c.ChainID, c.ChainType, rpcStatus)
		}

	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `Relayer CLI - Admin tool for managing the relayer platform

Usage:
  cli <command> [arguments]

Commands:
  create-tenant <name> <email>      Create a new tenant with an API key
  create-api-key <tenant-id> [label] Generate a new API key for a tenant
  create-wallet <chain-id>           Create a new hot wallet for a chain
  create-subscription <tenant-id>    Create a Stripe subscription for a tenant
  list-chains                        List all active chains
`)
}

func parseUUID(s string) (uuid.UUID, error) {
	return uuid.Parse(s)
}
