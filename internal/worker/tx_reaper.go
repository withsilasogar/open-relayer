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

// TxReaper detects stuck transactions and requeues or replaces them.
type TxReaper struct {
	txRepo       *repository.TransactionRepository
	chainRepo    *repository.ChainRepository
	queue        *queue.Queue
	chainClients map[uuid.UUID]chainpkg.ChainClient
	logger       *slog.Logger
}

func NewTxReaper(
	txRepo *repository.TransactionRepository,
	chainRepo *repository.ChainRepository,
	q *queue.Queue,
	chainClients map[uuid.UUID]chainpkg.ChainClient,
	logger *slog.Logger,
) *TxReaper {
	return &TxReaper{
		txRepo:       txRepo,
		chainRepo:    chainRepo,
		queue:        q,
		chainClients: chainClients,
		logger:       logger,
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
