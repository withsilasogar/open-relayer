CREATE TYPE tx_status AS ENUM (
    'queued',
    'pending',
    'confirmed',
    'failed',
    'dropped',
    'replaced'
);

CREATE TABLE transactions (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id        UUID NOT NULL REFERENCES tenants(id),
    chain_id         UUID NOT NULL REFERENCES chains(id),
    wallet_id        UUID REFERENCES wallets(id),
    target_address   TEXT NOT NULL,
    call_data        BYTEA NOT NULL,
    sender_address   TEXT NOT NULL,
    tx_hash          TEXT,
    nonce            BIGINT,
    gas_price        NUMERIC,
    gas_limit        BIGINT,
    gas_used         BIGINT,
    gas_cost_wei     NUMERIC,
    block_number     BIGINT,
    status           tx_status NOT NULL DEFAULT 'queued',
    attempts         INT NOT NULL DEFAULT 0,
    max_attempts     INT NOT NULL DEFAULT 5,
    error_message    TEXT,
    solana_signature TEXT,
    queued_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    submitted_at     TIMESTAMPTZ,
    confirmed_at     TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_tx_tenant ON transactions(tenant_id);
CREATE INDEX idx_tx_status ON transactions(status);
CREATE INDEX idx_tx_chain_status ON transactions(chain_id, status);
CREATE INDEX idx_tx_hash ON transactions(tx_hash);
CREATE INDEX idx_tx_tenant_created ON transactions(tenant_id, created_at DESC);
