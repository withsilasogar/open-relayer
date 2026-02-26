package worker

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
	chainpkg "github.com/rev/relayer/internal/chain"
	"github.com/rev/relayer/internal/queue"
	"github.com/rev/relayer/internal/repository"
)

// NonceResetter is implemented by nonce managers that support forced re-sync.
type NonceResetter interface {
	ResetNonce(ctx context.Context, address string) error
}

// TxReaper detects stuck transactions and requeues or replaces them.
// It also detects nonce gaps and forces nonce re-sync from chain.
type TxReaper struct {
	txRepo         *repository.TransactionRepository
	chainRepo      *repository.ChainRepository
	walletRepo     *repository.WalletRepository
	queue          *queue.Queue
	chainClients   map[uuid.UUID]chainpkg.ChainClient
	nonceResetters map[uuid.UUID]NonceResetter // keyed by chain DB UUID
	logger         *slog.Logger
}

func NewTxReaper(
	txRepo *repository.TransactionRepository,
	chainRepo *repository.ChainRepository,
	walletRepo *repository.WalletRepository,
	q *queue.Queue,
	chainClients map[uuid.UUID]chainpkg.ChainClient,
	nonceResetters map[uuid.UUID]NonceResetter,
	logger *slog.Logger,
) *TxReaper {
	return &TxReaper{
		txRepo:         txRepo,
		chainRepo:      chainRepo,
		walletRepo:     walletRepo,
		queue:          q,
		chainClients:   chainClients,
		nonceResetters: nonceResetters,
		logger:         logger,
	}
}

// Start runs the reaper loop. Blocks until ctx is cancelled.
func (r *TxReaper) Start(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reapStuckTransactions(ctx)
			r.detectNonceGaps(ctx)
		}
	}
}

func (r *TxReaper) reapStuckTransactions(ctx context.Context) {
	// EVM: stuck for > 5 minutes
	stuckTxs, err := r.txRepo.GetStuckPending(ctx, 5*time.Minute)
	if err != nil {
		r.logger.Error("failed to get stuck transactions", "error", err)
		return
	}

	for i := range stuckTxs {
		tx := &stuckTxs[i]

		chain, err := r.chainRepo.GetByID(ctx, tx.ChainID)
		if err != nil {
			continue
		}

		if tx.Attempts >= tx.MaxAttempts {
			_ = r.txRepo.UpdateStatusDropped(ctx, tx.ID)
			r.logger.Warn("stuck transaction dropped (max attempts)", "tx_id", tx.ID)
			continue
		}

		// Mark as queued and requeue
		// For EVM, a speed-up tx should be sent (same nonce, higher gas)
		// For simplicity, we requeue for reprocessing
		r.logger.Warn("requeuing stuck transaction",
			"tx_id", tx.ID,
			"chain", chain.Name,
			"stuck_since", tx.SubmittedAt,
		)

		payload, _ := json.Marshal(map[string]string{
			"transaction_id": tx.ID.String(),
		})

		qName := queue.QueueName(chain.Name)
		if err := r.queue.Enqueue(ctx, qName, payload); err != nil {
			r.logger.Error("failed to requeue stuck tx", "tx_id", tx.ID, "error", err)
		}
	}
}

// detectNonceGaps checks for nonce inconsistencies between what Redis thinks
// the next nonce is and what the chain reports. If a pending transaction was
// dropped from the mempool without the confirmer noticing, a nonce gap can
// block all subsequent transactions for that wallet. This forces a re-sync.
func (r *TxReaper) detectNonceGaps(ctx context.Context) {
	if len(r.nonceResetters) == 0 {
		return
	}

	// Check each chain's wallet for pending transactions that have been
	// pending far too long (> 10 minutes). If we find any, check the chain
	// directly and consider a nonce reset.
	stuckTxs, err := r.txRepo.GetStuckPending(ctx, 10*time.Minute)
	if err != nil {
		return
	}

	// Group by chain+wallet to avoid resetting the same nonce multiple times
	type walletKey struct {
		chainID  uuid.UUID
		walletID uuid.UUID
	}
	seen := make(map[walletKey]bool)

	for i := range stuckTxs {
		tx := &stuckTxs[i]
		if tx.WalletID == nil {
			continue
		}

		wk := walletKey{chainID: tx.ChainID, walletID: *tx.WalletID}
		if seen[wk] {
			continue
		}
		seen[wk] = true

		// Check if this transaction exists on chain
		client, ok := r.chainClients[tx.ChainID]
		if !ok {
			continue
		}

		txHash := ""
		if tx.TxHash != nil {
			txHash = *tx.TxHash
		}
		if txHash == "" {
			continue
		}

		status, err := client.GetTransactionStatus(ctx, txHash)
		if err != nil {
			continue
		}

		// If the tx is truly gone (not found = dropped from mempool), reset nonce
		if status.Status == chainpkg.TxStatusNotFound {
			resetter, ok := r.nonceResetters[tx.ChainID]
			if !ok {
				continue
			}

			wallet, err := r.walletRepo.GetByID(ctx, *tx.WalletID)
			if err != nil {
				continue
			}

			r.logger.Warn("nonce gap detected, resetting nonce from chain",
				"chain_id", tx.ChainID,
				"wallet", wallet.Address,
				"stuck_tx", tx.ID,
				"tx_hash", txHash,
			)

			if err := resetter.ResetNonce(ctx, wallet.Address); err != nil {
				r.logger.Error("failed to reset nonce", "wallet", wallet.Address, "error", err)
			}

			// Mark the dropped tx so it doesn't keep triggering resets
			_ = r.txRepo.UpdateStatusDropped(ctx, tx.ID)
		}
	}
}
