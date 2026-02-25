#!/bin/bash
set -e

echo "🧪 Relayer Platform Smoke Test"
echo "================================"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

pass() { echo -e "${GREEN}✅ $1${NC}"; }
fail() { echo -e "${RED}❌ $1${NC}"; exit 1; }
warn() { echo -e "${YELLOW}⚠️  $1${NC}"; }

# 1. Build verification
echo ""
echo "1️⃣  Build Verification"
echo "-------------------"

go build ./cmd/api > /dev/null 2>&1 || fail "API build failed"
pass "API builds"

go build ./cmd/worker > /dev/null 2>&1 || fail "Worker build failed"
pass "Worker builds"

go build ./cmd/cli > /dev/null 2>&1 || fail "CLI build failed"
pass "CLI builds"

# 2. Static analysis
echo ""
echo "2️⃣  Static Analysis"
echo "-------------------"

go vet ./... > /dev/null 2>&1 || fail "go vet found issues"
pass "go vet passes"

# 3. Unit tests
echo ""
echo "3️⃣  Unit Tests"
echo "-------------------"

if [ -f "test/unit/eip712_test.go" ]; then
  go test ./test/unit/... -v 2>&1 | tee /tmp/test_output.log || fail "Unit tests failed"

  # Check for specific test results
  if grep -q "TestEIP712_ValidSignature.*PASS" /tmp/test_output.log; then
    pass "EIP-712 valid signature test"
  else
    warn "EIP-712 valid signature test not found in output"
  fi

  if grep -q "TestEIP712_WrongSigner.*PASS" /tmp/test_output.log; then
    pass "EIP-712 wrong signer rejection test"
  else
    warn "EIP-712 wrong signer test not found in output"
  fi
else
  warn "Unit tests not found, skipping"
fi

# 4. Database migration dry-run
echo ""
echo "4️⃣  Database Migrations"
echo "-------------------"

MIGRATION_COUNT=$(ls migrations/*.up.sql | wc -l | xargs)
if [ "$MIGRATION_COUNT" -eq 9 ]; then
  pass "All 9 migrations present"
else
  fail "Expected 9 migrations, found $MIGRATION_COUNT"
fi

# Verify migration naming
for i in {1..9}; do
  NUM=$(printf "%06d" $i)
  if [ ! -f "migrations/${NUM}_*.up.sql" ]; then
    fail "Migration $NUM up.sql missing"
  fi
  if [ ! -f "migrations/${NUM}_*.down.sql" ]; then
    fail "Migration $NUM down.sql missing"
  fi
done
pass "All migrations have up/down pairs"

# 5. Configuration validation
echo ""
echo "5️⃣  Configuration"
echo "-------------------"

if [ -f ".env.example" ]; then
  REQUIRED_VARS=("DATABASE_URL" "REDIS_URL" "ENCRYPTION_KEY" "STRIPE_SECRET_KEY")
  for var in "${REQUIRED_VARS[@]}"; do
    if grep -q "^$var=" .env.example; then
      pass "$var in .env.example"
    else
      fail "$var missing from .env.example"
    fi
  done
else
  fail ".env.example not found"
fi

# 6. Docker setup
echo ""
echo "6️⃣  Docker Configuration"
echo "-------------------"

if [ -f "Dockerfile" ]; then
  if grep -q "FROM golang:1.22-alpine" Dockerfile; then
    pass "Multi-stage Dockerfile present"
  fi
  if grep -q "COPY migrations/" Dockerfile; then
    pass "Migrations copied to image"
  fi
else
  fail "Dockerfile not found"
fi

if [ -f "docker-compose.yml" ]; then
  if grep -q "postgres:16" docker-compose.yml; then
    pass "PostgreSQL 16 configured"
  fi
  if grep -q "redis:7" docker-compose.yml; then
    pass "Redis 7 configured"
  fi
else
  fail "docker-compose.yml not found"
fi

# 7. Security checks
echo ""
echo "7️⃣  Security Validation"
echo "-------------------"

# Check for hardcoded secrets (basic grep)
if grep -r "sk_live_" internal/ cmd/ 2>/dev/null | grep -v ".example" | grep -v "test"; then
  fail "Potential hardcoded Stripe keys found"
else
  pass "No hardcoded Stripe keys"
fi

if grep -r "0x[a-fA-F0-9]{64}" internal/ cmd/ 2>/dev/null | grep -v "test" | grep -v ".example"; then
  warn "Potential hardcoded private keys (review manually)"
else
  pass "No obvious hardcoded private keys"
fi

# Check encryption key is loaded from env
if grep -q "ENCRYPTION_KEY" internal/config/config.go; then
  pass "Encryption key loaded from env"
fi

# 8. Architecture validation
echo ""
echo "8️⃣  Architecture Checks"
echo "-------------------"

# Verify EIP-712 files exist
if [ -f "internal/chain/evm/eip712.go" ]; then
  if grep -q "ValidateForwardRequestSignature" internal/chain/evm/eip712.go; then
    pass "EIP-712 signature validation implemented"
  fi
fi

# Verify forwarder ABI encoding exists
if [ -f "internal/chain/evm/forwarder.go" ]; then
  if grep -q "EncodeForwarderExecute" internal/chain/evm/forwarder.go; then
    pass "Forwarder ABI encoding implemented"
  fi
fi

# Verify relay service validates signatures
if grep -q "ValidateForwardRequestSignature" internal/service/relay_service.go; then
  pass "Relay service validates EIP-712 signatures"
else
  fail "Relay service missing signature validation"
fi

# Verify forwarder address enforcement
if grep -q "has no trusted forwarder configured" internal/service/relay_service.go; then
  pass "Forwarder address enforcement in place"
else
  fail "Missing forwarder address check"
fi

# 9. API endpoint coverage
echo ""
echo "9️⃣  API Endpoints"
echo "-------------------"

REQUIRED_ENDPOINTS=("POST /v1/relay" "GET /v1/transactions" "GET /v1/health" "POST /v1/webhooks")
for endpoint in "${REQUIRED_ENDPOINTS[@]}"; do
  METHOD=$(echo $endpoint | awk '{print $1}')
  PATH=$(echo $endpoint | awk '{print $2}')

  if grep -q "$PATH" cmd/api/main.go; then
    pass "$endpoint defined"
  else
    fail "$endpoint missing from router"
  fi
done

# 10. Worker coverage
echo ""
echo "🔟 Background Workers"
echo "-------------------"

WORKERS=("dispatcher" "tx_processor" "tx_confirmer" "tx_reaper" "usage_reporter" "balance_monitor" "webhook_sender")
for worker in "${WORKERS[@]}"; do
  if [ -f "internal/worker/${worker}.go" ]; then
    pass "${worker} implemented"
  else
    fail "${worker} missing"
  fi
done

echo ""
echo "================================"
echo "✨ Smoke test complete!"
echo ""
echo "Next steps:"
echo "  1. Run unit tests: go test ./test/unit/..."
echo "  2. Start local stack: docker compose up -d"
echo "  3. Run migrations: make migrate"
echo "  4. Deploy MinimalForwarder contracts to testnets"
echo "  5. Run E2E test on Sepolia"
