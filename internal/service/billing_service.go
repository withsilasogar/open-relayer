package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/customer"
	"github.com/stripe/stripe-go/v81/subscription"
	"github.com/stripe/stripe-go/v81/usagerecord"

	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/repository"
)

type BillingService struct {
	tenantRepo *repository.TenantRepository
	usageRepo  *repository.UsageRepository
	priceID    string
	logger     *slog.Logger
}

func NewBillingService(
	tenantRepo *repository.TenantRepository,
	usageRepo *repository.UsageRepository,
	stripeSecretKey string,
	priceID string,
	logger *slog.Logger,
) *BillingService {
	stripe.Key = stripeSecretKey

	return &BillingService{
		tenantRepo: tenantRepo,
		usageRepo:  usageRepo,
		priceID:    priceID,
		logger:     logger,
	}
}

// CreateSubscription creates a Stripe customer and metered subscription for a tenant.
func (s *BillingService) CreateSubscription(ctx context.Context, tenantID uuid.UUID) error {
	tenant, err := s.tenantRepo.GetByID(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("get tenant: %w", err)
	}

	// Create Stripe customer
	custParams := &stripe.CustomerParams{
		Email: stripe.String(tenant.Email),
		Name:  stripe.String(tenant.Name),
		Metadata: map[string]string{
			"tenant_id": tenant.ID.String(),
		},
	}
	cust, err := customer.New(custParams)
	if err != nil {
		return fmt.Errorf("create stripe customer: %w", err)
	}

	// Create subscription with metered billing
	subParams := &stripe.SubscriptionParams{
		Customer: stripe.String(cust.ID),
		Items: []*stripe.SubscriptionItemsParams{
			{
				Price: stripe.String(s.priceID),
			},
		},
	}
	sub, err := subscription.New(subParams)
	if err != nil {
		return fmt.Errorf("create stripe subscription: %w", err)
	}

	// Get the subscription item ID for usage reporting
	var itemID string
	if len(sub.Items.Data) > 0 {
		itemID = sub.Items.Data[0].ID
	}

	// Update tenant with Stripe IDs
	if err := s.tenantRepo.UpdateStripeIDs(ctx, tenantID, cust.ID, sub.ID, itemID); err != nil {
		return fmt.Errorf("update tenant stripe ids: %w", err)
	}

	s.logger.Info("stripe subscription created",
		"tenant_id", tenantID,
		"customer_id", cust.ID,
		"subscription_id", sub.ID,
	)

	return nil
}

// ReportUsage reports unreported usage records to Stripe.
func (s *BillingService) ReportUsage(ctx context.Context, limit int) (int, error) {
	records, err := s.usageRepo.GetUnreported(ctx, limit)
	if err != nil {
		return 0, fmt.Errorf("get unreported usage: %w", err)
	}

	if len(records) == 0 {
		return 0, nil
	}

	// Group by tenant
	grouped := make(map[uuid.UUID][]models.UsageRecord)
	for _, r := range records {
		grouped[r.TenantID] = append(grouped[r.TenantID], r)
	}

	reported := 0
	for tenantID, tenantRecords := range grouped {
		tenant, err := s.tenantRepo.GetByID(ctx, tenantID)
		if err != nil {
			s.logger.Error("failed to get tenant for usage reporting", "tenant_id", tenantID, "error", err)
			continue
		}

		if tenant.StripeSubscriptionItemID == nil {
			s.logger.Warn("tenant has no stripe subscription item", "tenant_id", tenantID)
			continue
		}

		// Report total quantity for this batch
		totalQty := int64(0)
		for _, r := range tenantRecords {
			totalQty += int64(r.Quantity)
		}

		params := &stripe.UsageRecordParams{
			SubscriptionItem: stripe.String(*tenant.StripeSubscriptionItemID),
			Quantity:         stripe.Int64(totalQty),
			Timestamp:        stripe.Int64(time.Now().Unix()),
			Action:           stripe.String(string(stripe.UsageRecordActionIncrement)),
		}

		ur, err := usagerecord.New(params)
		if err != nil {
			s.logger.Error("failed to report usage to stripe", "tenant_id", tenantID, "error", err)
			continue
		}

		// Mark all records as reported
		for _, r := range tenantRecords {
			if err := s.usageRepo.MarkReported(ctx, r.ID, ur.ID); err != nil {
				s.logger.Error("failed to mark usage reported", "record_id", r.ID, "error", err)
			}
			reported++
		}
	}

	return reported, nil
}

// HandleSubscriptionUpdated handles Stripe subscription.updated webhook events.
func (s *BillingService) HandleSubscriptionUpdated(ctx context.Context, sub *stripe.Subscription) error {
	if sub.Customer == nil {
		return nil
	}

	tenant, err := s.tenantRepo.GetByStripeCustomerID(ctx, sub.Customer.ID)
	if err != nil {
		return fmt.Errorf("get tenant by stripe customer: %w", err)
	}

	switch sub.Status {
	case stripe.SubscriptionStatusActive:
		return s.tenantRepo.UpdateStatus(ctx, tenant.ID, models.TenantStatusActive)
	case stripe.SubscriptionStatusPastDue, stripe.SubscriptionStatusUnpaid:
		return s.tenantRepo.UpdateStatus(ctx, tenant.ID, models.TenantStatusSuspended)
	case stripe.SubscriptionStatusCanceled:
		return s.tenantRepo.UpdateStatus(ctx, tenant.ID, models.TenantStatusCancelled)
	}

	return nil
}

// GetUsageSummary returns the usage summary for a tenant for the current period.
func (s *BillingService) GetUsageSummary(ctx context.Context, tenantID uuid.UUID) (*models.UsageSummary, error) {
	return s.usageRepo.GetSummary(ctx, tenantID)
}
