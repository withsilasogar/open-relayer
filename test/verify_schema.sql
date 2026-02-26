-- Schema Verification Script
-- Run this after migrations to verify database integrity

\set QUIET on
\set ON_ERROR_STOP on

\echo ''
\echo '🔍 Verifying Database Schema'
\echo '=============================='

-- 1. Check all tables exist
\echo ''
\echo '1. Table Existence'
\echo '------------------'

SELECT CASE
  WHEN COUNT(*) = 8 THEN '✅ All 8 tables exist'
  ELSE '❌ Expected 8 tables, found ' || COUNT(*)::text
END as result
FROM information_schema.tables
WHERE table_schema = 'public'
  AND table_type = 'BASE TABLE'
  AND table_name IN ('tenants', 'api_keys', 'chains', 'wallets', 'transactions', 'usage_records', 'webhook_endpoints', 'webhook_deliveries');

-- 2. Check EIP-712 signature columns exist
\echo ''
\echo '2. Meta-Transaction Columns'
\echo '---------------------------'

SELECT CASE
  WHEN COUNT(*) = 2 THEN '✅ meta_tx_signature and forwarder_nonce columns exist'
  ELSE '❌ Missing EIP-712 signature columns'
END as result
FROM information_schema.columns
WHERE table_schema = 'public'
  AND table_name = 'transactions'
  AND column_name IN ('meta_tx_signature', 'forwarder_nonce');

-- 3. Check forwarder_address column exists
\echo ''
\echo '3. Forwarder Registry'
\echo '---------------------'

SELECT CASE
  WHEN EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_name = 'chains' AND column_name = 'forwarder_address'
  ) THEN '✅ chains.forwarder_address column exists'
  ELSE '❌ Missing forwarder_address column'
END as result;

-- 4. Check foreign key constraints
\echo ''
\echo '4. Foreign Key Constraints'
\echo '--------------------------'

SELECT COUNT(*)::text || ' foreign keys configured' as result
FROM information_schema.table_constraints
WHERE constraint_type = 'FOREIGN KEY'
  AND table_schema = 'public';

-- Expected: At least 10 foreign keys

-- 5. Check indexes exist
\echo ''
\echo '5. Performance Indexes'
\echo '----------------------'

SELECT COUNT(*)::text || ' indexes created' as result
FROM pg_indexes
WHERE schemaname = 'public';

-- Expected: 15+ indexes

-- 6. Verify chain seed data
\echo ''
\echo '6. Chain Seed Data'
\echo '------------------'

SELECT CASE
  WHEN COUNT(*) >= 7 THEN '✅ Chain seed data loaded (' || COUNT(*)::text || ' chains)'
  ELSE '❌ Expected 7 chains, found ' || COUNT(*)::text
END as result
FROM chains;

-- 7. Check EVM chains have forwarder support
\echo ''
\echo '7. Forwarder Configuration'
\echo '--------------------------'

SELECT
  chain_id,
  name,
  CASE
    WHEN forwarder_address IS NOT NULL THEN '✅ Configured'
    ELSE '❌ MISSING - Deploy MinimalForwarder!'
  END as forwarder_status
FROM chains
WHERE chain_type = 'evm' AND is_active = true
ORDER BY chain_id;

-- 8. Check tx_status enum
\echo ''
\echo '8. Transaction Status Enum'
\echo '--------------------------'

SELECT CASE
  WHEN COUNT(*) = 6 THEN '✅ tx_status enum has all 6 values'
  ELSE '❌ tx_status enum incomplete'
END as result
FROM unnest(enum_range(NULL::tx_status)) AS status;

-- 9. Verify wallet encryption fields
\echo ''
\echo '9. Wallet Security'
\echo '------------------'

SELECT CASE
  WHEN COUNT(*) = 2 THEN '✅ encrypted_key and key_nonce columns exist'
  ELSE '❌ Missing wallet encryption columns'
END as result
FROM information_schema.columns
WHERE table_name = 'wallets'
  AND column_name IN ('encrypted_key', 'key_nonce');

\echo ''
\echo '=============================='
\echo '✨ Schema verification complete'
\echo ''
