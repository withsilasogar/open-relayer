-- Add client-supplied idempotency key to transactions.
-- This allows clients to safely retry relay requests without creating duplicates.
-- The key is scoped per-tenant so different tenants can use the same key values.
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS idempotency_key VARCHAR(64);

-- Unique constraint: within a tenant, each idempotency key maps to exactly one transaction.
-- NULL keys are exempt (backwards-compatible with requests that omit the key).
CREATE UNIQUE INDEX IF NOT EXISTS idx_transactions_idempotency
    ON transactions (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

-- Prevent double-billing: each transaction can have at most one usage record.
-- If the confirmer or failure handler fires twice for the same tx, the second
-- INSERT is silently ignored.
CREATE UNIQUE INDEX IF NOT EXISTS idx_usage_records_transaction
    ON usage_records (transaction_id);

-- Prevent duplicate webhook deliveries: each (endpoint, transaction, event_type)
-- combination can have at most one delivery record. If EnqueueDelivery is called
-- twice for the same event, the second INSERT is silently ignored.
CREATE UNIQUE INDEX IF NOT EXISTS idx_webhook_deliveries_dedup
    ON webhook_deliveries (endpoint_id, transaction_id, event_type);
