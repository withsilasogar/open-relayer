package worker

import (
	"context"
	"log/slog"
	"math/big"
	"time"

	"github.com/google/uuid"
	chainpkg "github.com/rev/relayer/internal/chain"
	"github.com/rev/relayer/internal/config"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/repository"
	"github.com/rev/relayer/internal/service"
)

// TxConfirmer monitors pending transactions and updates their status.
type TxConfirmer struct {
	txRepo       *repository.TransactionRepository
	usageRepo    *repository.UsageRepository
	chainRepo    *repository.ChainRepository
	webhookSvc   *service.WebhookService
	chainClients map[uuid.UUID]chainpkg.ChainClient
	security     config.SecurityConfig
	logger       *slog.Logger
}

func NewTxConfirmer(
	txRepo *repository.TransactionRepository,
	usageRepo *repository.UsageRepository,
	chainRepo *repository.ChainRepository,
	webhookSvc *service.WebhookService,
	chainClients map[uuid.UUID]chainpkg.ChainClient,
	security config.SecurityConfig,
	logger *slog.Logger,
) *TxConfirmer {
	return &TxConfirmer{
		txRepo:       txRepo,
		usageRepo:    usageRepo,
		chainRepo:    chainRepo,
		webhookSvc:   webhookSvc,
		chainClients: chainClients,
		security:     security,
		logger:       logger,
	}
}

// Start runs the confirmation loop. Blocks until ctx is cancelled.
func (c *TxConfirmer) Start(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.checkPendingTransactions(ctx)
		}
	}
}

func (c *TxConfirmer) checkPendingTransactions(ctx context.Context) {
	txs, err := c.txRepo.GetPending(ctx)
	if err != nil {
		c.logger.Error("failed to get pending transactions", "error", err)
		return
	}

	for i := range txs {
		tx := &txs[i]

		client, ok := c.chainClients[tx.ChainID]
		if !ok {
			continue
		}

		txHash := ""
		if tx.TxHash != nil {
			txHash = *tx.TxHash
		} else if tx.SolanaSignature != nil {
			txHash = *tx.SolanaSignature
		}

		if txHash == "" {
			continue
		}

		status, err := client.GetTransactionStatus(ctx, txHash)
		if err != nil {
			c.logger.Error("failed to get tx status", "tx_id", tx.ID, "error", err)
			continue
		}

		switch status.Status {
		case chainpkg.TxStatusConfirmed:
			c.handleConfirmed(ctx, tx, status)
		case chainpkg.TxStatusFailed:
			c.handleFailed(ctx, tx, status)
		case chainpkg.TxStatusNotFound:
			// May have been dropped, will be handled by reaper
		}
	}
}

func (c *TxConfirmer) handleConfirmed(ctx context.Context, tx *models.Transaction, status *chainpkg.TxStatusResult) {
	gasCost := status.GasCost
	if gasCost == nil {
		gasCost = big.NewInt(0)
	}

	if err := c.txRepo.UpdateStatusConfirmed(ctx, tx.ID, status.BlockNumber, status.GasUsed, gasCost); err != nil {
		c.logger.Error("failed to update confirmed status", "tx_id", tx.ID, "error", err)
		return
	}

	// Create usage record
	now := time.Now()
	periodStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	periodEnd := periodStart.AddDate(0, 1, 0).Add(-time.Second)

	usage := &models.UsageRecord{
		TenantID:      tx.TenantID,
		TransactionID: tx.ID,
		ChainID:       tx.ChainID,
		Quantity:      1,
		GasCostWei:    gasCost,
		PeriodStart:   periodStart,
		PeriodEnd:     periodEnd,
	}

	if err := c.usageRepo.Create(ctx, usage); err != nil {
		c.logger.Error("failed to create usage record", "tx_id", tx.ID, "error", err)
	}

	// Trigger webhook
	c.webhookSvc.EnqueueDelivery(ctx, tx.TenantID, tx.ID, "tx.confirmed", map[string]interface{}{
		"event":        "tx.confirmed",
		"tx_id":        tx.ID.String(),
		"tx_hash":      tx.TxHash,
		"block_number": status.BlockNumber,
		"gas_used":     status.GasUsed,
	})

	c.logger.Info("transaction confirmed", "tx_id", tx.ID, "block", status.BlockNumber)
}

func (c *TxConfirmer) handleFailed(ctx context.Context, tx *models.Transaction, status *chainpkg.TxStatusResult) {
	if err := c.txRepo.UpdateStatusFailed(ctx, tx.ID, "transaction reverted on chain"); err != nil {
		c.logger.Error("failed to update failed status", "tx_id", tx.ID, "error", err)
		return
	}

	// --- Security: bill failed transactions to prevent free griefing ---
	// Reverted transactions still consume gas on-chain; the relayer pays.
	// Creating a usage record ensures the tenant is accountable.
	if c.security.BillFailedTransactions {
		gasCost := status.GasCost
		if gasCost == nil {
			gasCost = big.NewInt(0)
		}

		now := time.Now()
		periodStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		periodEnd := periodStart.AddDate(0, 1, 0).Add(-time.Second)

		usage := &models.UsageRecord{
			TenantID:      tx.TenantID,
			TransactionID: tx.ID,
			ChainID:       tx.ChainID,
			Quantity:      1,
			GasCostWei:    gasCost,
			PeriodStart:   periodStart,
			PeriodEnd:     periodEnd,
		}

		if err := c.usageRepo.Create(ctx, usage); err != nil {
			c.logger.Error("failed to create usage record for failed tx", "tx_id", tx.ID, "error", err)
		}
	}

	c.webhookSvc.EnqueueDelivery(ctx, tx.TenantID, tx.ID, "tx.failed", map[string]interface{}{
		"event":    "tx.failed",
		"tx_id":    tx.ID.String(),
		"reason":   "reverted",
		"gas_used": status.GasUsed,
	})

	c.logger.Warn("transaction failed on chain", "tx_id", tx.ID, "gas_used", status.GasUsed)
}
