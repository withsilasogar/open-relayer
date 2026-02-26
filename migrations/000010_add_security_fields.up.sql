-- Add per-chain gas limit override (NULL = use global default from config)
ALTER TABLE chains ADD COLUMN IF NOT EXISTS max_gas_limit BIGINT;

-- Add per-chain max calldata size override
ALTER TABLE chains ADD COLUMN IF NOT EXISTS max_calldata_bytes INT;

-- Track original gas price on transactions for speed-up ceiling enforcement
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS original_gas_price NUMERIC;

-- Add failure reason categorization for retry logic
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS failure_type VARCHAR(32);
COMMENT ON COLUMN transactions.failure_type IS 'permanent or transient — controls retry behavior';

-- Add gas cost tracking to failed transactions (previously only tracked for confirmed)
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS gas_cost_wei NUMERIC;

-- Index for reaper nonce gap detection: find stuck pending txs by wallet
CREATE INDEX IF NOT EXISTS idx_transactions_wallet_pending
    ON transactions (wallet_id, status, submitted_at)
    WHERE status = 'pending' AND wallet_id IS NOT NULL;
