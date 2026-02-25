ALTER TABLE transactions
    ADD COLUMN meta_tx_signature BYTEA,
    ADD COLUMN forwarder_nonce   BIGINT;
