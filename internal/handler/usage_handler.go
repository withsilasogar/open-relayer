package handler

import (
	"encoding/json"
	"net/http"

	"github.com/rev/relayer/internal/middleware"
	"github.com/rev/relayer/internal/service"
)

type UsageHandler struct {
	billingService *service.BillingService
}

func NewUsageHandler(billingService *service.BillingService) *UsageHandler {
	return &UsageHandler{billingService: billingService}
}

func (h *UsageHandler) GetUsage(w http.ResponseWriter, r *http.Request) {
	tenant := middleware.TenantFromContext(r.Context())
	if tenant == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	summary, err := h.billingService.GetUsageSummary(r.Context(), tenant.ID)
	if err != nil {
		// Return empty usage if no records yet
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"total_relays":    0,
			"total_gas_cost":  "0",
			"period_start":    nil,
			"period_end":      nil,
		})
		return
	}

	gasCost := "0"
	if summary.TotalGasCostWei != nil {
		gasCost = summary.TotalGasCostWei.String()
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"total_relays":   summary.TotalRelays,
		"total_gas_cost": gasCost,
		"period_start":   summary.PeriodStart.UTC().Format("2006-01-02T15:04:05Z"),
		"period_end":     summary.PeriodEnd.UTC().Format("2006-01-02T15:04:05Z"),
	})
}
