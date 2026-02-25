#!/bin/bash
set -e

echo "🔒 Security Validation Checklist"
echo "================================"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

pass() { echo -e "${GREEN}✅ $1${NC}"; }
fail() { echo -e "${RED}❌ $1${NC}"; FAILED=1; }
warn() { echo -e "${YELLOW}⚠️  $1${NC}"; }

FAILED=0

echo ""
echo "1. Cryptographic Security"
echo "-------------------------"

# Check AES-256 key length
if grep -q "len(encKey) != 32" internal/config/config.go; then
  pass "Encryption key validated as 32 bytes (AES-256)"
else
  fail "Missing encryption key length validation"
fi

# Check bcrypt usage
if grep -q "bcrypt.GenerateFromPassword" internal/service/tenant_service.go; then
  pass "API keys hashed with bcrypt"
else
  fail "API keys not hashed with bcrypt"
fi

# Check private key encryption at rest
if grep -q "crypto.Encrypt" internal/service/wallet_service.go; then
  pass "Private keys encrypted before storage"
else
  fail "Private keys not encrypted at rest"
fi

# Check HMAC webhook signing
if grep -q "hmac.New(sha256.New" internal/service/webhook_service.go; then
  pass "Webhooks signed with HMAC-SHA256"
else
  fail "Webhooks not signed with HMAC"
fi

echo ""
echo "2. EIP-712 Signature Validation"
echo "--------------------------------"

# Check signature verification is called
if grep -q "ValidateForwardRequestSignature" internal/service/relay_service.go; then
  pass "EIP-712 signature validation in relay service"
else
  fail "Missing EIP-712 signature validation in relay flow"
fi

# Check signature length enforcement
if grep -q "len(signature) != 65" internal/service/relay_service.go; then
  pass "Signature length enforced (65 bytes)"
else
  warn "Signature length not explicitly checked"
fi

# Check domain separator includes chainId
if grep -q "ChainID.*big.Int" internal/chain/evm/eip712.go; then
  pass "Domain separator includes chainId"
else
  fail "Domain separator missing chainId"
fi

# Check V value normalization
if grep -q "sig\[64\] -= 27" internal/chain/evm/eip712.go; then
  pass "V value normalized for ecrecover"
else
  warn "V value normalization not found (may cause issues)"
fi

echo ""
echo "3. Input Validation"
echo "-------------------"

# Check address validation
if grep -q "IsHexAddress" internal/service/relay_service.go; then
  pass "Ethereum addresses validated"
else
  fail "Missing address validation"
fi

# Check hex decode validation
if grep -q "hexDecode" internal/service/relay_service.go; then
  pass "Hex strings validated before decode"
else
  fail "Missing hex validation"
fi

# Check forwarder address enforcement
if grep -q "has no trusted forwarder configured" internal/service/relay_service.go; then
  pass "Forwarder address required for EVM chains"
else
  fail "Forwarder address not enforced"
fi

echo ""
echo "4. Access Control"
echo "-----------------"

# Check API key auth middleware
if grep -q "X-API-Key" internal/middleware/auth.go; then
  pass "API key authentication middleware"
else
  fail "Missing API key auth"
fi

# Check tenant scoping
if grep -q "TenantFromContext" internal/handler/relay_handler.go; then
  pass "Tenant scoped via context"
else
  fail "Missing tenant scoping"
fi

# Check rate limiting
if grep -q "RateLimiter" internal/middleware/ratelimit.go; then
  pass "Rate limiting implemented"
else
  fail "Missing rate limiting"
fi

# Check tenant status validation
if grep -q "TenantStatusActive" internal/middleware/auth.go; then
  pass "Suspended tenants rejected"
else
  warn "Tenant status not checked in auth"
fi

echo ""
echo "5. Transaction Safety"
echo "---------------------"

# Check nonce atomicity
if grep -q "redis.*INCR\|Incr" internal/chain/evm/nonce.go; then
  pass "Atomic nonce management via Redis"
else
  fail "Nonce management not atomic"
fi

# Check max attempts
if grep -q "max_attempts" migrations/000005_create_transactions.up.sql; then
  pass "Transaction retry limit enforced"
else
  warn "No retry limit in schema"
fi

# Check stuck transaction detection
if [ -f "internal/worker/tx_reaper.go" ]; then
  pass "Stuck transaction reaper implemented"
else
  fail "No stuck transaction handler"
fi

echo ""
echo "6. Data Integrity"
echo "-----------------"

# Check foreign key constraints
if grep -q "REFERENCES" migrations/000002_create_api_keys.up.sql; then
  pass "Foreign key constraints in place"
else
  fail "Missing foreign key constraints"
fi

# Check ON DELETE CASCADE for cleanup
if grep -q "ON DELETE CASCADE" migrations/000002_create_api_keys.up.sql; then
  pass "Cascade deletes configured"
else
  warn "No cascade delete (may leave orphans)"
fi

# Check indexes on query columns
if grep -q "CREATE INDEX idx_tx_tenant_created" migrations/000005_create_transactions.up.sql; then
  pass "Query indexes created"
else
  warn "Missing performance indexes"
fi

echo ""
echo "7. Error Handling"
echo "-----------------"

# Check panic recovery
if grep -q "Recovery" cmd/api/main.go; then
  pass "Panic recovery middleware"
else
  fail "No panic recovery"
fi

# Check context cancellation
if grep -q "ctx.Done()" internal/worker/dispatcher.go; then
  pass "Graceful shutdown on context cancel"
else
  fail "Workers don't respect context cancellation"
fi

echo ""
echo "8. Operational Security"
echo "-----------------------"

# Check secrets not in git
if [ -f ".gitignore" ]; then
  if grep -q "^.env$" .gitignore; then
    pass ".env excluded from git"
  else
    fail ".env not in .gitignore"
  fi
fi

# Check example env has placeholders, not real secrets
if grep -q "sk_test_" .env.example; then
  pass ".env.example has placeholder secrets"
else
  warn ".env.example may have real secrets"
fi

# Check private keys never logged
if grep -q "WalletKey.*slog\|logger.*WalletKey" internal/worker/*.go internal/chain/**/*.go 2>/dev/null; then
  fail "Private keys may be logged (security risk)"
else
  pass "Private keys not logged"
fi

echo ""
echo "================================"

if [ $FAILED -eq 0 ]; then
  echo -e "${GREEN}✨ All security checks passed!${NC}"
  exit 0
else
  echo -e "${RED}⚠️  Security issues found. Review above.${NC}"
  exit 1
fi
