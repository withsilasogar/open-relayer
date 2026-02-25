CREATE TABLE wallets (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_id           UUID NOT NULL REFERENCES chains(id),
    address            TEXT NOT NULL,
    encrypted_key      BYTEA NOT NULL,
    key_nonce          BYTEA NOT NULL,
    nonce              BIGINT NOT NULL DEFAULT 0,
    balance_wei        NUMERIC NOT NULL DEFAULT 0,
    is_active          BOOLEAN NOT NULL DEFAULT true,
    last_balance_check TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_wallets_chain ON wallets(chain_id);
CREATE UNIQUE INDEX idx_wallets_chain_address ON wallets(chain_id, address);
