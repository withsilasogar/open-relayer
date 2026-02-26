package repository

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rev/relayer/internal/models"
)

type UsageRepository struct {
	db *pgxpool.Pool
}

func NewUsageRepository(db *pgxpool.Pool) *UsageRepository {
	return &UsageRepository{db: db}
}

// Create inserts a usage record for a transaction. The unique index on
// transaction_id ensures that duplicate calls (e.g. confirmer re-processing
// the same tx) are silently ignored, preventing double-billing.
func (r *UsageRepository) Create(ctx context.Context, u *models.UsageRecord) error {
	gasCostStr := "0"
	if u.GasCostWei != nil {
		gasCostStr = u.GasCostWei.String()
	}

	query := `
		INSERT INTO usage_records (tenant_id, transaction_id, chain_id, quantity, gas_cost_wei, period_start, period_end)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (transaction_id) DO NOTHING
		RETURNING id, created_at`

	err := r.db.QueryRow(ctx, query,
		u.TenantID, u.TransactionID, u.ChainID, u.Quantity, gasCostStr,
		u.PeriodStart, u.PeriodEnd,
	).Scan(&u.ID, &u.CreatedAt)

	// pgx returns ErrNoRows when ON CONFLICT DO NOTHING fires — that's
	// expected and means the record already existed (no double-billing).
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func (r *UsageRepository) GetUnreported(ctx context.Context, limit int) ([]models.UsageRecord, error) {
	query := `
		SELECT id, tenant_id, transaction_id, chain_id, quantity, gas_cost_wei::text,
		       reported_to_stripe, stripe_usage_record_id, period_start, period_end, created_at
		FROM usage_records
		WHERE reported_to_stripe = false
		ORDER BY created_at ASC
		LIMIT $1`

	rows, err := r.db.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("get unreported usage: %w", err)
	}
	defer rows.Close()

	var records []models.UsageRecord
	for rows.Next() {
		var u models.UsageRecord
		var gasCostStr *string
		if err := rows.Scan(
			&u.ID, &u.TenantID, &u.TransactionID, &u.ChainID, &u.Quantity,
			&gasCostStr, &u.ReportedToStripe, &u.StripeUsageRecordID,
			&u.PeriodStart, &u.PeriodEnd, &u.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan usage record: %w", err)
		}
		if gasCostStr != nil {
			u.GasCostWei = new(big.Int)
			u.GasCostWei.SetString(*gasCostStr, 10)
		}
		records = append(records, u)
	}
	return records, rows.Err()
}

func (r *UsageRepository) MarkReported(ctx context.Context, id uuid.UUID, stripeRecordID string) error {
	query := `
		UPDATE usage_records
		SET reported_to_stripe = true, stripe_usage_record_id = $2
		WHERE id = $1`

	_, err := r.db.Exec(ctx, query, id, stripeRecordID)
	return err
}

func (r *UsageRepository) GetSummary(ctx context.Context, tenantID uuid.UUID) (*models.UsageSummary, error) {
	query := `
		SELECT tenant_id, MIN(period_start), MAX(period_end),
		       COALESCE(SUM(quantity), 0), COALESCE(SUM(gas_cost_wei), 0)::text
		FROM usage_records
		WHERE tenant_id = $1
		  AND period_start >= date_trunc('month', now())
		GROUP BY tenant_id`

	s := &models.UsageSummary{}
	var totalGasStr string
	err := r.db.QueryRow(ctx, query, tenantID).Scan(
		&s.TenantID, &s.PeriodStart, &s.PeriodEnd, &s.TotalRelays, &totalGasStr,
	)
	if err != nil {
		return nil, fmt.Errorf("get usage summary: %w", err)
	}
	s.TotalGasCostWei = new(big.Int)
	s.TotalGasCostWei.SetString(totalGasStr, 10)
	return s, nil
}
