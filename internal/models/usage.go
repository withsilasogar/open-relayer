package models

import (
	"math/big"
	"time"

	"github.com/google/uuid"
)

type UsageRecord struct {
	ID                   uuid.UUID `json:"id"`
	TenantID             uuid.UUID `json:"tenant_id"`
	TransactionID        uuid.UUID `json:"transaction_id"`
	ChainID              uuid.UUID `json:"chain_id"`
	Quantity             int       `json:"quantity"`
	GasCostWei           *big.Int  `json:"gas_cost_wei,omitempty"`
	ReportedToStripe     bool      `json:"reported_to_stripe"`
	StripeUsageRecordID  *string   `json:"stripe_usage_record_id,omitempty"`
	PeriodStart          time.Time `json:"period_start"`
	PeriodEnd            time.Time `json:"period_end"`
	CreatedAt            time.Time `json:"created_at"`
}

type UsageSummary struct {
	TenantID       uuid.UUID `json:"tenant_id"`
	PeriodStart    time.Time `json:"period_start"`
	PeriodEnd      time.Time `json:"period_end"`
	TotalRelays    int64     `json:"total_relays"`
	TotalGasCostWei *big.Int `json:"total_gas_cost_wei"`
}
