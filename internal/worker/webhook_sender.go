package worker

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/rev/relayer/internal/repository"
	"github.com/rev/relayer/internal/service"
)

// WebhookSender delivers pending webhooks to tenant endpoints.
type WebhookSender struct {
	webhookRepo *repository.WebhookRepository
	httpClient  *http.Client
	logger      *slog.Logger
}

func NewWebhookSender(
	webhookRepo *repository.WebhookRepository,
	logger *slog.Logger,
) *WebhookSender {
	return &WebhookSender{
		webhookRepo: webhookRepo,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		logger: logger,
	}
}

// Retry backoff schedule
var retryBackoffs = []time.Duration{
	1 * time.Minute,
	5 * time.Minute,
	30 * time.Minute,
	2 * time.Hour,
	24 * time.Hour,
}

// Start runs the webhook delivery loop. Blocks until ctx is cancelled.
func (w *WebhookSender) Start(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.deliverWebhooks(ctx)
		}
	}
}

func (w *WebhookSender) deliverWebhooks(ctx context.Context) {
	deliveries, err := w.webhookRepo.GetPendingDeliveries(ctx, 100)
	if err != nil {
		w.logger.Error("failed to get pending webhook deliveries", "error", err)
		return
	}

	for i := range deliveries {
		d := &deliveries[i]

		// Get endpoint for signing
		endpoint, err := w.webhookRepo.GetEndpointByID(ctx, d.EndpointID)
		if err != nil {
			w.logger.Error("failed to get webhook endpoint", "endpoint_id", d.EndpointID, "error", err)
			continue
		}

		// Sign payload
		signature := service.SignPayload(d.Payload, endpoint.Secret)

		// Send HTTP request
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(d.Payload))
		if err != nil {
			w.logger.Error("failed to create webhook request", "error", err)
			continue
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Webhook-Signature", signature)
		req.Header.Set("X-Webhook-Event", d.EventType)
		req.Header.Set("X-Idempotency-Key", d.ID.String())

		resp, err := w.httpClient.Do(req)
		if err != nil {
			w.handleFailure(ctx, d.ID, d.Attempts, 0)
			w.logger.Error("webhook delivery failed", "delivery_id", d.ID, "error", err)
			continue
		}
		resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if err := w.webhookRepo.MarkDelivered(ctx, d.ID, resp.StatusCode); err != nil {
				w.logger.Error("failed to mark webhook delivered", "delivery_id", d.ID, "error", err)
			}
		} else {
			w.handleFailure(ctx, d.ID, d.Attempts, resp.StatusCode)
		}
	}
}

func (w *WebhookSender) handleFailure(ctx context.Context, deliveryID uuid.UUID, attempts int, statusCode int) {
	if attempts >= len(retryBackoffs) {
		w.logger.Error("webhook delivery exhausted all retries", "delivery_id", deliveryID)
		return
	}

	nextRetry := time.Now().Add(retryBackoffs[attempts])

	if err := w.webhookRepo.MarkRetry(ctx, deliveryID, statusCode, nextRetry); err != nil {
		w.logger.Error("failed to schedule webhook retry", "delivery_id", deliveryID, "error", err)
	}

	w.logger.Warn("webhook delivery failed, scheduling retry",
		"delivery_id", deliveryID,
		"attempt", attempts+1,
		"next_retry", nextRetry,
		"status_code", statusCode,
	)
}
