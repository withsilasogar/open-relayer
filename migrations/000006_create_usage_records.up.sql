CREATE TABLE usage_records (
    id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id              UUID NOT NULL REFERENCES tenants(id),
    transaction_id         UUID NOT NULL REFERENCES transactions(id),
    chain_id               UUID NOT NULL REFERENCES chains(id),
    quantity               INT NOT NULL DEFAULT 1,
    gas_cost_wei           NUMERIC,
    reported_to_stripe     BOOLEAN NOT NULL DEFAULT false,
    stripe_usage_record_id TEXT,
    period_start           TIMESTAMPTZ NOT NULL,
    period_end             TIMESTAMPTZ NOT NULL,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_usage_tenant ON usage_records(tenant_id);
CREATE INDEX idx_usage_unreported ON usage_records(reported_to_stripe) WHERE reported_to_stripe = false;
CREATE INDEX idx_usage_period ON usage_records(tenant_id, period_start, period_end);
