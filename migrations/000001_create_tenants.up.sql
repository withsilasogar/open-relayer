CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE tenants (
    id                          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                        TEXT NOT NULL,
    email                       TEXT NOT NULL UNIQUE,
    stripe_customer_id          TEXT UNIQUE,
    stripe_subscription_id      TEXT UNIQUE,
    stripe_subscription_item_id TEXT,
    status                      TEXT NOT NULL DEFAULT 'active'
                                CHECK (status IN ('active', 'suspended', 'cancelled')),
    rate_limit                  INT NOT NULL DEFAULT 100,
    created_at                  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_tenants_email ON tenants(email);
CREATE INDEX idx_tenants_stripe_customer ON tenants(stripe_customer_id);
