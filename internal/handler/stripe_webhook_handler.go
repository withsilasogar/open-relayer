package handler

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/webhook"

	"github.com/rev/relayer/internal/service"
)

type StripeWebhookHandler struct {
	billingService *service.BillingService
	webhookSecret  string
	logger         *slog.Logger
}

func NewStripeWebhookHandler(
	billingService *service.BillingService,
	webhookSecret string,
	logger *slog.Logger,
) *StripeWebhookHandler {
	return &StripeWebhookHandler{
		billingService: billingService,
		webhookSecret:  webhookSecret,
		logger:         logger,
	}
}

func (h *StripeWebhookHandler) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 65536))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read body")
		return
	}

	event, err := webhook.ConstructEvent(body, r.Header.Get("Stripe-Signature"), h.webhookSecret)
	if err != nil {
		h.logger.Error("stripe webhook signature verification failed", "error", err)
		writeError(w, http.StatusBadRequest, "invalid signature")
		return
	}

	h.logger.Info("stripe webhook received", "type", event.Type)

	switch event.Type {
	case "customer.subscription.updated", "customer.subscription.deleted":
		var sub stripe.Subscription
		if err := json.Unmarshal(event.Data.Raw, &sub); err != nil {
			h.logger.Error("failed to parse subscription event", "error", err)
			writeError(w, http.StatusBadRequest, "invalid event data")
			return
		}
		if err := h.billingService.HandleSubscriptionUpdated(r.Context(), &sub); err != nil {
			h.logger.Error("failed to handle subscription update", "error", err)
		}

	case "invoice.payment_failed":
		h.logger.Warn("invoice payment failed", "event_id", event.ID)
		// Could suspend tenant here
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"received": true}`))
}
