DROP INDEX IF EXISTS idx_transactions_wallet_pending;
ALTER TABLE transactions DROP COLUMN IF EXISTS gas_cost_wei;
ALTER TABLE transactions DROP COLUMN IF EXISTS failure_type;
ALTER TABLE transactions DROP COLUMN IF EXISTS original_gas_price;
ALTER TABLE chains DROP COLUMN IF EXISTS max_calldata_bytes;
ALTER TABLE chains DROP COLUMN IF EXISTS max_gas_limit;
