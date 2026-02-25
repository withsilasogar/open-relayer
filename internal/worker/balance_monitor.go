package worker

import (
	"context"
	"log/slog"
	"math/big"
	"time"

	"github.com/google/uuid"
	chainpkg "github.com/rev/relayer/internal/chain"
	"github.com/rev/relayer/internal/repository"
)

// BalanceMonitor periodically checks wallet balances and logs warnings.
type BalanceMonitor struct {
	walletRepo   *repository.WalletRepository
	chainClients map[uuid.UUID]chainpkg.ChainClient
	logger       *slog.Logger
}

func NewBalanceMonitor(
	walletRepo *repository.WalletRepository,
	chainClients map[uuid.UUID]chainpkg.ChainClient,
	logger *slog.Logger,
) *BalanceMonitor {
	return &BalanceMonitor{
		walletRepo:   walletRepo,
		chainClients: chainClients,
		logger:       logger,
	}
}

// Minimum balance thresholds (in wei/lamports)
var minBalanceThresholds = map[string]*big.Int{
	"evm":    new(big.Int).Mul(big.NewInt(1e16), big.NewInt(1)), // 0.01 ETH
	"solana": big.NewInt(100_000_000),                            // 0.1 SOL
}

// Start runs the balance monitoring loop. Blocks until ctx is cancelled.
func (b *BalanceMonitor) Start(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.checkBalances(ctx)
		}
	}
}

func (b *BalanceMonitor) checkBalances(ctx context.Context) {
	wallets, err := b.walletRepo.ListAll(ctx)
	if err != nil {
		b.logger.Error("failed to list wallets for balance check", "error", err)
		return
	}

	for i := range wallets {
		w := &wallets[i]

		client, ok := b.chainClients[w.ChainID]
		if !ok {
			continue
		}

		balance, err := client.GetBalance(ctx, w.Address)
		if err != nil {
			b.logger.Error("failed to get balance",
				"wallet_id", w.ID,
				"address", w.Address,
				"error", err,
			)
			continue
		}

		if err := b.walletRepo.UpdateBalance(ctx, w.ID, balance); err != nil {
			b.logger.Error("failed to update balance", "wallet_id", w.ID, "error", err)
		}

		// Check threshold
		threshold, ok := minBalanceThresholds[client.ChainType()]
		if ok && balance.Cmp(threshold) < 0 {
			b.logger.Warn("LOW WALLET BALANCE",
				"wallet_id", w.ID,
				"address", w.Address,
				"balance", balance.String(),
				"threshold", threshold.String(),
				"chain_type", client.ChainType(),
			)
		}
	}
}
