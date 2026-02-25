package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rev/relayer/internal/models"
)

type ChainRepository struct {
	db *pgxpool.Pool
}

func NewChainRepository(db *pgxpool.Pool) *ChainRepository {
	return &ChainRepository{db: db}
}

func (r *ChainRepository) GetByChainID(ctx context.Context, chainID int64) (*models.Chain, error) {
	c := &models.Chain{}
	query := `
		SELECT id, chain_id, name, display_name, rpc_url, chain_type, native_currency,
		       block_time_ms, is_testnet, is_active, explorer_url, forwarder_address, created_at
		FROM chains WHERE chain_id = $1`

	err := r.db.QueryRow(ctx, query, chainID).Scan(
		&c.ID, &c.ChainID, &c.Name, &c.DisplayName, &c.RPCURL, &c.ChainType,
		&c.NativeCurrency, &c.BlockTimeMs, &c.IsTestnet, &c.IsActive,
		&c.ExplorerURL, &c.ForwarderAddress, &c.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get chain: %w", err)
	}
	return c, nil
}

func (r *ChainRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.Chain, error) {
	c := &models.Chain{}
	query := `
		SELECT id, chain_id, name, display_name, rpc_url, chain_type, native_currency,
		       block_time_ms, is_testnet, is_active, explorer_url, forwarder_address, created_at
		FROM chains WHERE id = $1`

	err := r.db.QueryRow(ctx, query, id).Scan(
		&c.ID, &c.ChainID, &c.Name, &c.DisplayName, &c.RPCURL, &c.ChainType,
		&c.NativeCurrency, &c.BlockTimeMs, &c.IsTestnet, &c.IsActive,
		&c.ExplorerURL, &c.ForwarderAddress, &c.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get chain: %w", err)
	}
	return c, nil
}

func (r *ChainRepository) ListActive(ctx context.Context) ([]models.Chain, error) {
	query := `
		SELECT id, chain_id, name, display_name, rpc_url, chain_type, native_currency,
		       block_time_ms, is_testnet, is_active, explorer_url, forwarder_address, created_at
		FROM chains WHERE is_active = true ORDER BY chain_id`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list chains: %w", err)
	}
	defer rows.Close()

	var chains []models.Chain
	for rows.Next() {
		var c models.Chain
		if err := rows.Scan(
			&c.ID, &c.ChainID, &c.Name, &c.DisplayName, &c.RPCURL, &c.ChainType,
			&c.NativeCurrency, &c.BlockTimeMs, &c.IsTestnet, &c.IsActive,
			&c.ExplorerURL, &c.ForwarderAddress, &c.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan chain: %w", err)
		}
		chains = append(chains, c)
	}
	return chains, rows.Err()
}

func (r *ChainRepository) UpdateRPCURL(ctx context.Context, id uuid.UUID, rpcURL string) error {
	query := `UPDATE chains SET rpc_url = $2 WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id, rpcURL)
	return err
}
