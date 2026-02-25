package repository

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rev/relayer/internal/models"
)

type WalletRepository struct {
	db *pgxpool.Pool
}

func NewWalletRepository(db *pgxpool.Pool) *WalletRepository {
	return &WalletRepository{db: db}
}

func (r *WalletRepository) Create(ctx context.Context, w *models.Wallet) error {
	query := `
		INSERT INTO wallets (chain_id, address, encrypted_key, key_nonce, nonce, balance_wei, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at`

	balStr := "0"
	if w.BalanceWei != nil {
		balStr = w.BalanceWei.String()
	}

	return r.db.QueryRow(ctx, query,
		w.ChainID, w.Address, w.EncryptedKey, w.KeyNonce,
		w.Nonce, balStr, w.IsActive,
	).Scan(&w.ID, &w.CreatedAt)
}

func (r *WalletRepository) GetActiveByChain(ctx context.Context, chainID uuid.UUID) (*models.Wallet, error) {
	w := &models.Wallet{}
	query := `
		SELECT id, chain_id, address, encrypted_key, key_nonce, nonce, balance_wei,
		       is_active, last_balance_check, created_at
		FROM wallets
		WHERE chain_id = $1 AND is_active = true
		ORDER BY balance_wei DESC
		LIMIT 1`

	var balStr string
	err := r.db.QueryRow(ctx, query, chainID).Scan(
		&w.ID, &w.ChainID, &w.Address, &w.EncryptedKey, &w.KeyNonce,
		&w.Nonce, &balStr, &w.IsActive, &w.LastBalanceCheck, &w.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get active wallet: %w", err)
	}
	w.BalanceWei = new(big.Int)
	w.BalanceWei.SetString(balStr, 10)
	return w, nil
}

func (r *WalletRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.Wallet, error) {
	w := &models.Wallet{}
	query := `
		SELECT id, chain_id, address, encrypted_key, key_nonce, nonce, balance_wei,
		       is_active, last_balance_check, created_at
		FROM wallets WHERE id = $1`

	var balStr string
	err := r.db.QueryRow(ctx, query, id).Scan(
		&w.ID, &w.ChainID, &w.Address, &w.EncryptedKey, &w.KeyNonce,
		&w.Nonce, &balStr, &w.IsActive, &w.LastBalanceCheck, &w.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get wallet: %w", err)
	}
	w.BalanceWei = new(big.Int)
	w.BalanceWei.SetString(balStr, 10)
	return w, nil
}

func (r *WalletRepository) IncrementNonce(ctx context.Context, id uuid.UUID) (int64, error) {
	var nonce int64
	query := `UPDATE wallets SET nonce = nonce + 1 WHERE id = $1 RETURNING nonce - 1`
	err := r.db.QueryRow(ctx, query, id).Scan(&nonce)
	return nonce, err
}

func (r *WalletRepository) SetNonce(ctx context.Context, id uuid.UUID, nonce int64) error {
	query := `UPDATE wallets SET nonce = $2 WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id, nonce)
	return err
}

func (r *WalletRepository) UpdateBalance(ctx context.Context, id uuid.UUID, balance *big.Int) error {
	query := `UPDATE wallets SET balance_wei = $2, last_balance_check = $3 WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id, balance.String(), time.Now())
	return err
}

func (r *WalletRepository) ListAll(ctx context.Context) ([]models.Wallet, error) {
	query := `
		SELECT id, chain_id, address, encrypted_key, key_nonce, nonce, balance_wei,
		       is_active, last_balance_check, created_at
		FROM wallets WHERE is_active = true ORDER BY created_at`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list wallets: %w", err)
	}
	defer rows.Close()

	return scanWallets(rows)
}

func scanWallets(rows pgx.Rows) ([]models.Wallet, error) {
	var wallets []models.Wallet
	for rows.Next() {
		var w models.Wallet
		var balStr string
		if err := rows.Scan(
			&w.ID, &w.ChainID, &w.Address, &w.EncryptedKey, &w.KeyNonce,
			&w.Nonce, &balStr, &w.IsActive, &w.LastBalanceCheck, &w.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan wallet: %w", err)
		}
		w.BalanceWei = new(big.Int)
		w.BalanceWei.SetString(balStr, 10)
		wallets = append(wallets, w)
	}
	return wallets, rows.Err()
}
