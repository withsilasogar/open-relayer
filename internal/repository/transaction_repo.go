package repository

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rev/relayer/internal/models"
)

type TransactionRepository struct {
	db *pgxpool.Pool
}

func NewTransactionRepository(db *pgxpool.Pool) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) Create(ctx context.Context, tx *models.Transaction) error {
	query := `
		INSERT INTO transactions (tenant_id, chain_id, target_address, call_data, sender_address, status, meta_tx_signature, forwarder_nonce, idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, queued_at, created_at, updated_at`

	return r.db.QueryRow(ctx, query,
		tx.TenantID, tx.ChainID, tx.TargetAddress, tx.CallData, tx.SenderAddress, tx.Status,
		tx.MetaTxSignature, tx.ForwarderNonce, tx.IdempotencyKey,
	).Scan(&tx.ID, &tx.QueuedAt, &tx.CreatedAt, &tx.UpdatedAt)
}

// GetByIdempotencyKey returns the existing transaction for the given tenant
// and idempotency key, or nil if no match exists.
func (r *TransactionRepository) GetByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (*models.Transaction, error) {
	tx := &models.Transaction{}
	var gasPriceStr, gasCostStr *string

	query := `
		SELECT id, tenant_id, chain_id, wallet_id, idempotency_key, target_address, call_data, sender_address,
		       tx_hash, nonce, gas_price::text, gas_limit, gas_used, gas_cost_wei::text,
		       block_number, status, attempts, max_attempts, error_message,
		       solana_signature, meta_tx_signature, forwarder_nonce,
		       queued_at, submitted_at, confirmed_at, created_at, updated_at
		FROM transactions WHERE tenant_id = $1 AND idempotency_key = $2`

	err := r.db.QueryRow(ctx, query, tenantID, key).Scan(
		&tx.ID, &tx.TenantID, &tx.ChainID, &tx.WalletID, &tx.IdempotencyKey,
		&tx.TargetAddress, &tx.CallData, &tx.SenderAddress, &tx.TxHash, &tx.Nonce, &gasPriceStr,
		&tx.GasLimit, &tx.GasUsed, &gasCostStr, &tx.BlockNumber,
		&tx.Status, &tx.Attempts, &tx.MaxAttempts, &tx.ErrorMessage,
		&tx.SolanaSignature, &tx.MetaTxSignature, &tx.ForwarderNonce,
		&tx.QueuedAt, &tx.SubmittedAt, &tx.ConfirmedAt,
		&tx.CreatedAt, &tx.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	if gasPriceStr != nil {
		tx.GasPrice = new(big.Int)
		tx.GasPrice.SetString(*gasPriceStr, 10)
	}
	if gasCostStr != nil {
		tx.GasCostWei = new(big.Int)
		tx.GasCostWei.SetString(*gasCostStr, 10)
	}
	return tx, nil
}

func (r *TransactionRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.Transaction, error) {
	tx := &models.Transaction{}
	var gasPriceStr, gasCostStr *string

	query := `
		SELECT id, tenant_id, chain_id, wallet_id, idempotency_key, target_address, call_data, sender_address,
		       tx_hash, nonce, gas_price::text, gas_limit, gas_used, gas_cost_wei::text,
		       block_number, status, attempts, max_attempts, error_message,
		       solana_signature, meta_tx_signature, forwarder_nonce,
		       queued_at, submitted_at, confirmed_at, created_at, updated_at
		FROM transactions WHERE id = $1`

	err := r.db.QueryRow(ctx, query, id).Scan(
		&tx.ID, &tx.TenantID, &tx.ChainID, &tx.WalletID, &tx.IdempotencyKey,
		&tx.TargetAddress, &tx.CallData, &tx.SenderAddress, &tx.TxHash, &tx.Nonce, &gasPriceStr,
		&tx.GasLimit, &tx.GasUsed, &gasCostStr, &tx.BlockNumber,
		&tx.Status, &tx.Attempts, &tx.MaxAttempts, &tx.ErrorMessage,
		&tx.SolanaSignature, &tx.MetaTxSignature, &tx.ForwarderNonce,
		&tx.QueuedAt, &tx.SubmittedAt, &tx.ConfirmedAt,
		&tx.CreatedAt, &tx.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get transaction: %w", err)
	}

	if gasPriceStr != nil {
		tx.GasPrice = new(big.Int)
		tx.GasPrice.SetString(*gasPriceStr, 10)
	}
	if gasCostStr != nil {
		tx.GasCostWei = new(big.Int)
		tx.GasCostWei.SetString(*gasCostStr, 10)
	}
	return tx, nil
}

func (r *TransactionRepository) List(ctx context.Context, filter models.TransactionFilter) ([]models.Transaction, error) {
	query := `
		SELECT id, tenant_id, chain_id, wallet_id, idempotency_key, target_address, call_data, sender_address,
		       tx_hash, nonce, gas_price::text, gas_limit, gas_used, gas_cost_wei::text,
		       block_number, status, attempts, max_attempts, error_message,
		       solana_signature, meta_tx_signature, forwarder_nonce,
		       queued_at, submitted_at, confirmed_at, created_at, updated_at
		FROM transactions WHERE 1=1`

	args := []interface{}{}
	argIdx := 1

	if filter.TenantID != nil {
		query += fmt.Sprintf(" AND tenant_id = $%d", argIdx)
		args = append(args, *filter.TenantID)
		argIdx++
	}
	if filter.ChainID != nil {
		query += fmt.Sprintf(" AND chain_id = $%d", argIdx)
		args = append(args, *filter.ChainID)
		argIdx++
	}
	if filter.Status != nil {
		query += fmt.Sprintf(" AND status = $%d", argIdx)
		args = append(args, *filter.Status)
		argIdx++
	}
	if filter.Cursor != nil {
		query += fmt.Sprintf(" AND created_at < (SELECT created_at FROM transactions WHERE id = $%d)", argIdx)
		args = append(args, *filter.Cursor)
		argIdx++
	}

	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d", argIdx)
	args = append(args, limit)

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()

	var txs []models.Transaction
	for rows.Next() {
		var tx models.Transaction
		var gasPriceStr, gasCostStr *string
		if err := rows.Scan(
			&tx.ID, &tx.TenantID, &tx.ChainID, &tx.WalletID, &tx.IdempotencyKey,
			&tx.TargetAddress, &tx.CallData, &tx.SenderAddress, &tx.TxHash, &tx.Nonce, &gasPriceStr,
			&tx.GasLimit, &tx.GasUsed, &gasCostStr, &tx.BlockNumber,
			&tx.Status, &tx.Attempts, &tx.MaxAttempts, &tx.ErrorMessage,
			&tx.SolanaSignature, &tx.MetaTxSignature, &tx.ForwarderNonce,
			&tx.QueuedAt, &tx.SubmittedAt, &tx.ConfirmedAt,
			&tx.CreatedAt, &tx.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan transaction: %w", err)
		}
		if gasPriceStr != nil {
			tx.GasPrice = new(big.Int)
			tx.GasPrice.SetString(*gasPriceStr, 10)
		}
		if gasCostStr != nil {
			tx.GasCostWei = new(big.Int)
			tx.GasCostWei.SetString(*gasCostStr, 10)
		}
		txs = append(txs, tx)
	}
	return txs, rows.Err()
}

func (r *TransactionRepository) UpdateStatusPending(ctx context.Context, id uuid.UUID, walletID uuid.UUID, txHash string, nonce int64, gasPrice *big.Int, gasLimit int64) error {
	query := `
		UPDATE transactions
		SET status = 'pending', wallet_id = $2, tx_hash = $3, nonce = $4,
		    gas_price = $5, gas_limit = $6, submitted_at = $7, attempts = attempts + 1,
		    updated_at = now()
		WHERE id = $1`

	gasPriceStr := "0"
	if gasPrice != nil {
		gasPriceStr = gasPrice.String()
	}

	_, err := r.db.Exec(ctx, query, id, walletID, txHash, nonce, gasPriceStr, gasLimit, time.Now())
	return err
}

func (r *TransactionRepository) UpdateStatusConfirmed(ctx context.Context, id uuid.UUID, blockNumber, gasUsed int64, gasCost *big.Int) error {
	query := `
		UPDATE transactions
		SET status = 'confirmed', block_number = $2, gas_used = $3, gas_cost_wei = $4,
		    confirmed_at = $5, updated_at = now()
		WHERE id = $1`

	gasCostStr := "0"
	if gasCost != nil {
		gasCostStr = gasCost.String()
	}

	_, err := r.db.Exec(ctx, query, id, blockNumber, gasUsed, gasCostStr, time.Now())
	return err
}

func (r *TransactionRepository) UpdateStatusFailed(ctx context.Context, id uuid.UUID, errMsg string) error {
	query := `
		UPDATE transactions
		SET status = 'failed', error_message = $2, updated_at = now()
		WHERE id = $1`

	_, err := r.db.Exec(ctx, query, id, errMsg)
	return err
}

func (r *TransactionRepository) UpdateStatusDropped(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE transactions SET status = 'dropped', updated_at = now() WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id)
	return err
}

func (r *TransactionRepository) IncrementAttempts(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE transactions SET attempts = attempts + 1, updated_at = now() WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id)
	return err
}

func (r *TransactionRepository) GetPending(ctx context.Context) ([]models.Transaction, error) {
	return r.listByStatus(ctx, models.TxStatusPending)
}

func (r *TransactionRepository) GetStuckPending(ctx context.Context, olderThan time.Duration) ([]models.Transaction, error) {
	query := `
		SELECT id, tenant_id, chain_id, wallet_id, idempotency_key, target_address, call_data, sender_address,
		       tx_hash, nonce, gas_price::text, gas_limit, gas_used, gas_cost_wei::text,
		       block_number, status, attempts, max_attempts, error_message,
		       solana_signature, meta_tx_signature, forwarder_nonce,
		       queued_at, submitted_at, confirmed_at, created_at, updated_at
		FROM transactions
		WHERE status = 'pending' AND submitted_at < $1
		ORDER BY submitted_at ASC`

	cutoff := time.Now().Add(-olderThan)
	rows, err := r.db.Query(ctx, query, cutoff)
	if err != nil {
		return nil, fmt.Errorf("get stuck pending: %w", err)
	}
	defer rows.Close()
	return scanTransactions(rows)
}

func (r *TransactionRepository) UpdateSolanaSignature(ctx context.Context, id uuid.UUID, sig string) error {
	query := `UPDATE transactions SET solana_signature = $2, status = 'pending', submitted_at = $3, attempts = attempts + 1, updated_at = now() WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id, sig, time.Now())
	return err
}

func (r *TransactionRepository) listByStatus(ctx context.Context, status models.TxStatus) ([]models.Transaction, error) {
	query := `
		SELECT id, tenant_id, chain_id, wallet_id, idempotency_key, target_address, call_data, sender_address,
		       tx_hash, nonce, gas_price::text, gas_limit, gas_used, gas_cost_wei::text,
		       block_number, status, attempts, max_attempts, error_message,
		       solana_signature, meta_tx_signature, forwarder_nonce,
		       queued_at, submitted_at, confirmed_at, created_at, updated_at
		FROM transactions WHERE status = $1 ORDER BY created_at ASC`

	rows, err := r.db.Query(ctx, query, status)
	if err != nil {
		return nil, fmt.Errorf("list by status: %w", err)
	}
	defer rows.Close()
	return scanTransactions(rows)
}

func scanTransactions(rows interface {
	Next() bool
	Scan(dest ...interface{}) error
	Err() error
}) ([]models.Transaction, error) {
	var txs []models.Transaction
	for rows.Next() {
		var tx models.Transaction
		var gasPriceStr, gasCostStr *string
		if err := rows.Scan(
			&tx.ID, &tx.TenantID, &tx.ChainID, &tx.WalletID, &tx.IdempotencyKey,
			&tx.TargetAddress, &tx.CallData, &tx.SenderAddress, &tx.TxHash, &tx.Nonce, &gasPriceStr,
			&tx.GasLimit, &tx.GasUsed, &gasCostStr, &tx.BlockNumber,
			&tx.Status, &tx.Attempts, &tx.MaxAttempts, &tx.ErrorMessage,
			&tx.SolanaSignature, &tx.MetaTxSignature, &tx.ForwarderNonce,
			&tx.QueuedAt, &tx.SubmittedAt, &tx.ConfirmedAt,
			&tx.CreatedAt, &tx.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan transaction: %w", err)
		}
		if gasPriceStr != nil {
			tx.GasPrice = new(big.Int)
			tx.GasPrice.SetString(*gasPriceStr, 10)
		}
		if gasCostStr != nil {
			tx.GasCostWei = new(big.Int)
			tx.GasCostWei.SetString(*gasCostStr, 10)
		}
		txs = append(txs, tx)
	}
	return txs, rows.Err()
}
