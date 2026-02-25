package models

import (
	"time"

	"github.com/google/uuid"
)

type TenantStatus string

const (
	TenantStatusActive    TenantStatus = "active"
	TenantStatusSuspended TenantStatus = "suspended"
	TenantStatusCancelled TenantStatus = "cancelled"
)

type Tenant struct {
	ID                       uuid.UUID    `json:"id"`
	Name                     string       `json:"name"`
	Email                    string       `json:"email"`
	StripeCustomerID         *string      `json:"stripe_customer_id,omitempty"`
	StripeSubscriptionID     *string      `json:"stripe_subscription_id,omitempty"`
	StripeSubscriptionItemID *string      `json:"stripe_subscription_item_id,omitempty"`
	Status                   TenantStatus `json:"status"`
	RateLimit                int          `json:"rate_limit"`
	CreatedAt                time.Time    `json:"created_at"`
	UpdatedAt                time.Time    `json:"updated_at"`
}
