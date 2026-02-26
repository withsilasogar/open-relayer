DROP INDEX IF EXISTS idx_webhook_deliveries_dedup;
DROP INDEX IF EXISTS idx_usage_records_transaction;
DROP INDEX IF EXISTS idx_transactions_idempotency;
ALTER TABLE transactions DROP COLUMN IF EXISTS idempotency_key;
