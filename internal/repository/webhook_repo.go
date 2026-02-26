package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rev/relayer/internal/models"
)

type WebhookRepository struct {
	db *pgxpool.Pool
}

func NewWebhookRepository(db *pgxpool.Pool) *WebhookRepository {
	return &WebhookRepository{db: db}
}

func (r *WebhookRepository) CreateEndpoint(ctx context.Context, ep *models.WebhookEndpoint) error {
	query := `
		INSERT INTO webhook_endpoints (tenant_id, url, secret, events)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`

	return r.db.QueryRow(ctx, query, ep.TenantID, ep.URL, ep.Secret, ep.Events).
		Scan(&ep.ID, &ep.CreatedAt)
}

func (r *WebhookRepository) GetEndpointsByTenant(ctx context.Context, tenantID uuid.UUID) ([]models.WebhookEndpoint, error) {
	query := `
		SELECT id, tenant_id, url, secret, events, is_active, created_at
		FROM webhook_endpoints
		WHERE tenant_id = $1 AND is_active = true`

	rows, err := r.db.Query(ctx, query, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get webhook endpoints: %w", err)
	}
	defer rows.Close()

	var endpoints []models.WebhookEndpoint
	for rows.Next() {
		var ep models.WebhookEndpoint
		if err := rows.Scan(&ep.ID, &ep.TenantID, &ep.URL, &ep.Secret, &ep.Events,
			&ep.IsActive, &ep.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan webhook endpoint: %w", err)
		}
		endpoints = append(endpoints, ep)
	}
	return endpoints, rows.Err()
}

// CreateDelivery inserts a webhook delivery record. The unique index on
// (endpoint_id, transaction_id, event_type) ensures that duplicate calls
// (e.g. EnqueueDelivery fired twice for the same event) are silently ignored.
func (r *WebhookRepository) CreateDelivery(ctx context.Context, d *models.WebhookDelivery) error {
	query := `
		INSERT INTO webhook_deliveries (endpoint_id, transaction_id, event_type, payload, next_retry_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (endpoint_id, transaction_id, event_type) DO NOTHING
		RETURNING id, created_at`

	err := r.db.QueryRow(ctx, query, d.EndpointID, d.TransactionID, d.EventType, d.Payload, time.Now()).
		Scan(&d.ID, &d.CreatedAt)

	// pgx returns ErrNoRows when ON CONFLICT DO NOTHING fires — the delivery
	// already exists, which is the correct idempotent outcome.
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func (r *WebhookRepository) GetPendingDeliveries(ctx context.Context, limit int) ([]models.WebhookDelivery, error) {
	query := `
		SELECT id, endpoint_id, transaction_id, event_type, payload,
		       response_status, attempts, delivered, next_retry_at, created_at
		FROM webhook_deliveries
		WHERE delivered = false AND next_retry_at <= now()
		ORDER BY next_retry_at ASC
		LIMIT $1`

	rows, err := r.db.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("get pending deliveries: %w", err)
	}
	defer rows.Close()

	var deliveries []models.WebhookDelivery
	for rows.Next() {
		var d models.WebhookDelivery
		if err := rows.Scan(&d.ID, &d.EndpointID, &d.TransactionID, &d.EventType, &d.Payload,
			&d.ResponseStatus, &d.Attempts, &d.Delivered, &d.NextRetryAt, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan webhook delivery: %w", err)
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

func (r *WebhookRepository) MarkDelivered(ctx context.Context, id uuid.UUID, statusCode int) error {
	query := `
		UPDATE webhook_deliveries
		SET delivered = true, response_status = $2, attempts = attempts + 1
		WHERE id = $1`

	_, err := r.db.Exec(ctx, query, id, statusCode)
	return err
}

func (r *WebhookRepository) MarkRetry(ctx context.Context, id uuid.UUID, statusCode int, nextRetry time.Time) error {
	query := `
		UPDATE webhook_deliveries
		SET response_status = $2, attempts = attempts + 1, next_retry_at = $3
		WHERE id = $1`

	_, err := r.db.Exec(ctx, query, id, statusCode, nextRetry)
	return err
}

func (r *WebhookRepository) GetEndpointByID(ctx context.Context, id uuid.UUID) (*models.WebhookEndpoint, error) {
	ep := &models.WebhookEndpoint{}
	query := `
		SELECT id, tenant_id, url, secret, events, is_active, created_at
		FROM webhook_endpoints WHERE id = $1`

	err := r.db.QueryRow(ctx, query, id).Scan(
		&ep.ID, &ep.TenantID, &ep.URL, &ep.Secret, &ep.Events, &ep.IsActive, &ep.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get webhook endpoint: %w", err)
	}
	return ep, nil
}
