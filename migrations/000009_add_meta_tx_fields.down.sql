ALTER TABLE transactions
    DROP COLUMN IF EXISTS meta_tx_signature,
    DROP COLUMN IF EXISTS forwarder_nonce;
