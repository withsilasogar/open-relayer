package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/rev/relayer/internal/service"
)

// UsageReporter periodically reports unreported usage records to Stripe.
type UsageReporter struct {
	billingService *service.BillingService
	logger         *slog.Logger
}

func NewUsageReporter(billingService *service.BillingService, logger *slog.Logger) *UsageReporter {
	return &UsageReporter{
		billingService: billingService,
		logger:         logger,
	}
}

// Start runs the usage reporting loop. Blocks until ctx is cancelled.
func (u *UsageReporter) Start(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			u.reportUsage(ctx)
		}
	}
}

func (u *UsageReporter) reportUsage(ctx context.Context) {
	reported, err := u.billingService.ReportUsage(ctx, 500)
	if err != nil {
		u.logger.Error("failed to report usage", "error", err)
		return
	}

	if reported > 0 {
		u.logger.Info("usage reported to stripe", "count", reported)
	}
}
