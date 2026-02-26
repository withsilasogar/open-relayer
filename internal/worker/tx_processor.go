package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	chainpkg "github.com/rev/relayer/internal/chain"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/queue"
	"github.com/rev/relayer/internal/repository"
	"github.com/rev/relayer/internal/service"
)

// TxProcessor processes queued transactions by submitting them to the chain.
type TxProcessor struct {
	txRepo       *repository.TransactionRepository
	walletRepo   *repository.WalletRepository
	chainRepo    *repository.ChainRepository
	walletSvc    *service.WalletService
	chainClients map[uuid.UUID]chainpkg.ChainClient // keyed by chain DB UUID
	queue        *queue.Queue
	logger       *slog.Logger
}

func NewTxProcessor(
	txRepo *repository.TransactionRepository,
	walletRepo *repository.WalletRepository,
	chainRepo *repository.ChainRepository,
	walletSvc *service.WalletService,
	chainClients map[uuid.UUID]chainpkg.ChainClient,
	q *queue.Queue,
	logger *slog.Logger,
) *TxProcessor {
	return &TxProcessor{
		txRepo:       txRepo,
		walletRepo:   walletRepo,
		chainRepo:    chainRepo,
		walletSvc:    walletSvc,
		chainClients: chainClients,
		queue:        q,
		logger:       logger,
	}
}

func (p *TxProcessor) Process(ctx context.Context, txID uuid.UUID) error {
	// Load transaction
	tx, err := p.txRepo.GetByID(ctx, txID)
	if err != nil {
		return fmt.Errorf("load transaction: %w", err)
	}

	if tx.Status != models.TxStatusQueued {
		p.logger.Warn("transaction not in queued state, skipping", "tx_id", txID, "status", tx.Status)
		return nil
	}

	if tx.Attempts >= tx.MaxAttempts {
		_ = p.txRepo.UpdateStatusFailed(ctx, txID, "max attempts exceeded")
		return fmt.Errorf("max attempts exceeded")
	}

	// Get chain info
	chain, err := p.chainRepo.GetByID(ctx, tx.ChainID)
	if err != nil {
		return fmt.Errorf("get chain: %w", err)
	}

	// Get chain client
	client, ok := p.chainClients[chain.ID]
	if !ok {
		return fmt.Errorf("no chain client for %s", chain.Name)
	}

	// Get wallet
	wallet, err := p.walletRepo.GetActiveByChain(ctx, chain.ID)
	if err != nil {
		return fmt.Errorf("get wallet: %w", err)
	}

	// Decrypt wallet key
	walletKey, err := p.walletSvc.DecryptWalletKey(wallet)
	if err != nil {
		return fmt.Errorf("decrypt wallet key: %w", err)
	}

	// Build submit request
	req := chainpkg.SubmitRequest{
		TargetAddress: tx.TargetAddress,
		CallData:      tx.CallData,
		SenderAddress: tx.SenderAddress,
		WalletAddress: wallet.Address,
		WalletKey:     walletKey,
		Signature:     tx.MetaTxSignature,
	}
	if chain.ForwarderAddress != nil {
		req.ForwarderAddress = *chain.ForwarderAddress
	}
	if tx.ForwarderNonce != nil {
		req.ForwarderNonce = uint64(*tx.ForwarderNonce)
	}

	// Submit to chain
	result, err := client.SubmitTransaction(ctx, req)
	if err != nil {
		_ = p.txRepo.IncrementAttempts(ctx, txID)

		// --- Security: distinguish permanent failures from transient ones ---
		// Reverts, simulation failures, and signature errors should NOT be retried
		// because they will fail again and waste gas on each attempt.
		if isPermanentError(err) {
			_ = p.txRepo.UpdateStatusFailed(ctx, txID, err.Error())
			p.logger.Warn("transaction permanently failed (not retryable)",
				"tx_id", txID, "error", err)
			return fmt.Errorf("submit transaction (permanent): %w", err)
		}

		// Transient error: requeue if under max attempts
		if tx.Attempts+1 < tx.MaxAttempts {
			payload, _ := json.Marshal(map[string]string{"transaction_id": txID.String()})
			_ = p.queue.Enqueue(ctx, queue.QueueName(chain.Name), payload)
			p.logger.Warn("transaction submission failed, requeued",
				"tx_id", txID, "attempts", tx.Attempts+1, "error", err)
		} else {
			_ = p.txRepo.UpdateStatusFailed(ctx, txID, err.Error())
		}
		return fmt.Errorf("submit transaction: %w", err)
	}

	// Update transaction with on-chain data
	if result.TxHash != "" {
		if err := p.txRepo.UpdateStatusPending(ctx, txID, wallet.ID, result.TxHash,
			int64(result.Nonce), result.GasPrice, int64(result.GasLimit)); err != nil {
			return fmt.Errorf("update tx status: %w", err)
		}
	} else if result.SolanaSignature != "" {
		if err := p.txRepo.UpdateSolanaSignature(ctx, txID, result.SolanaSignature); err != nil {
			return fmt.Errorf("update solana signature: %w", err)
		}
	}

	p.logger.Info("transaction submitted to chain",
		"tx_id", txID,
		"chain", chain.Name,
		"tx_hash", result.TxHash,
		"solana_sig", result.SolanaSignature,
	)

	return nil
}

// isPermanentError returns true if the error indicates a condition that
// will not resolve on retry (reverts, bad signatures, simulation failures).
// Transient errors (network timeouts, nonce too low) return false.
func isPermanentError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())

	permanentPatterns := []string{
		"execution reverted",
		"pre-submission simulation failed",
		"forwarder.verify() returned false",
		"forwarder.verify() reverted",
		"signature",
		"invalid opcode",
		"out of gas",         // user-specified gas too low — won't change on retry
		"exceeds maximum",    // gas ceiling rejection
		"calldata size",      // calldata too large
		"sender address is blocked",
	}

	for _, pattern := range permanentPatterns {
		if strings.Contains(msg, pattern) {
			return true
		}
	}
	return false
}
