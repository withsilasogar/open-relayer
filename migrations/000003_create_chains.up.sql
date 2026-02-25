CREATE TABLE chains (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_id          BIGINT NOT NULL UNIQUE,
    name              TEXT NOT NULL,
    display_name      TEXT NOT NULL,
    rpc_url           TEXT NOT NULL DEFAULT '',
    chain_type        TEXT NOT NULL CHECK (chain_type IN ('evm', 'solana')),
    native_currency   TEXT NOT NULL,
    block_time_ms     INT NOT NULL DEFAULT 12000,
    is_testnet        BOOLEAN NOT NULL DEFAULT false,
    is_active         BOOLEAN NOT NULL DEFAULT true,
    explorer_url      TEXT,
    forwarder_address TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
