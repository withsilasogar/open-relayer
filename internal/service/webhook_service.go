package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/repository"
)

type WebhookService struct {
	webhookRepo *repository.WebhookRepository
	logger      *slog.Logger
}

func NewWebhookService(
	webhookRepo *repository.WebhookRepository,
	logger *slog.Logger,
) *WebhookService {
	return &WebhookService{
		webhookRepo: webhookRepo,
		logger:      logger,
	}
}

type CreateWebhookRequest struct {
	URL    string   `json:"url"`
	Events []string `json:"events"`
}

type CreateWebhookResponse struct {
	ID     uuid.UUID `json:"id"`
	URL    string    `json:"url"`
	Secret string    `json:"secret"`
	Events []string  `json:"events"`
}

// CreateEndpoint registers a new webhook endpoint for a tenant.
func (s *WebhookService) CreateEndpoint(ctx context.Context, tenantID uuid.UUID, req CreateWebhookRequest) (*CreateWebhookResponse, error) {
	secret, err := generateWebhookSecret()
	if err != nil {
		return nil, fmt.Errorf("generate webhook secret: %w", err)
	}

	events := req.Events
	if len(events) == 0 {
		events = []string{"tx.confirmed", "tx.failed"}
	}

	ep := &models.WebhookEndpoint{
		TenantID: tenantID,
		URL:      req.URL,
		Secret:   secret,
		Events:   events,
		IsActive: true,
	}

	if err := s.webhookRepo.CreateEndpoint(ctx, ep); err != nil {
		return nil, fmt.Errorf("create webhook endpoint: %w", err)
	}

	return &CreateWebhookResponse{
		ID:     ep.ID,
		URL:    ep.URL,
		Secret: secret,
		Events: events,
	}, nil
}

// EnqueueDelivery creates webhook delivery records for a transaction event.
func (s *WebhookService) EnqueueDelivery(ctx context.Context, tenantID, txID uuid.UUID, eventType string, payload interface{}) error {
	endpoints, err := s.webhookRepo.GetEndpointsByTenant(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("get webhook endpoints: %w", err)
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}

	for _, ep := range endpoints {
		// Check if endpoint subscribes to this event
		if !containsEvent(ep.Events, eventType) {
			continue
		}

		delivery := &models.WebhookDelivery{
			EndpointID:    ep.ID,
			TransactionID: txID,
			EventType:     eventType,
			Payload:       payloadBytes,
		}

		if err := s.webhookRepo.CreateDelivery(ctx, delivery); err != nil {
			s.logger.Error("failed to create webhook delivery",
				"endpoint_id", ep.ID, "tx_id", txID, "error", err)
		}
	}

	return nil
}

// SignPayload creates an HMAC-SHA256 signature for a webhook payload.
func SignPayload(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func generateWebhookSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "whsec_" + hex.EncodeToString(b), nil
}

func containsEvent(events []string, event string) bool {
	for _, e := range events {
		if e == event || e == "*" {
			return true
		}
	}
	return false
}
