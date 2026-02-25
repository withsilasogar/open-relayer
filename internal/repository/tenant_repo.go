package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rev/relayer/internal/models"
)

type TenantRepository struct {
	db *pgxpool.Pool
}

func NewTenantRepository(db *pgxpool.Pool) *TenantRepository {
	return &TenantRepository{db: db}
}

func (r *TenantRepository) Create(ctx context.Context, t *models.Tenant) error {
	query := `
		INSERT INTO tenants (name, email, status, rate_limit)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at, updated_at`

	return r.db.QueryRow(ctx, query, t.Name, t.Email, t.Status, t.RateLimit).
		Scan(&t.ID, &t.CreatedAt, &t.UpdatedAt)
}

func (r *TenantRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.Tenant, error) {
	t := &models.Tenant{}
	query := `
		SELECT id, name, email, stripe_customer_id, stripe_subscription_id,
		       stripe_subscription_item_id, status, rate_limit, created_at, updated_at
		FROM tenants WHERE id = $1`

	err := r.db.QueryRow(ctx, query, id).Scan(
		&t.ID, &t.Name, &t.Email, &t.StripeCustomerID, &t.StripeSubscriptionID,
		&t.StripeSubscriptionItemID, &t.Status, &t.RateLimit, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get tenant: %w", err)
	}
	return t, nil
}

func (r *TenantRepository) GetByEmail(ctx context.Context, email string) (*models.Tenant, error) {
	t := &models.Tenant{}
	query := `
		SELECT id, name, email, stripe_customer_id, stripe_subscription_id,
		       stripe_subscription_item_id, status, rate_limit, created_at, updated_at
		FROM tenants WHERE email = $1`

	err := r.db.QueryRow(ctx, query, email).Scan(
		&t.ID, &t.Name, &t.Email, &t.StripeCustomerID, &t.StripeSubscriptionID,
		&t.StripeSubscriptionItemID, &t.Status, &t.RateLimit, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get tenant by email: %w", err)
	}
	return t, nil
}

func (r *TenantRepository) GetByStripeCustomerID(ctx context.Context, customerID string) (*models.Tenant, error) {
	t := &models.Tenant{}
	query := `
		SELECT id, name, email, stripe_customer_id, stripe_subscription_id,
		       stripe_subscription_item_id, status, rate_limit, created_at, updated_at
		FROM tenants WHERE stripe_customer_id = $1`

	err := r.db.QueryRow(ctx, query, customerID).Scan(
		&t.ID, &t.Name, &t.Email, &t.StripeCustomerID, &t.StripeSubscriptionID,
		&t.StripeSubscriptionItemID, &t.Status, &t.RateLimit, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get tenant by stripe customer: %w", err)
	}
	return t, nil
}

func (r *TenantRepository) UpdateStripeIDs(ctx context.Context, id uuid.UUID, customerID, subscriptionID, itemID string) error {
	query := `
		UPDATE tenants
		SET stripe_customer_id = $2, stripe_subscription_id = $3,
		    stripe_subscription_item_id = $4, updated_at = now()
		WHERE id = $1`

	_, err := r.db.Exec(ctx, query, id, customerID, subscriptionID, itemID)
	return err
}

func (r *TenantRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status models.TenantStatus) error {
	query := `UPDATE tenants SET status = $2, updated_at = now() WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id, status)
	return err
}
