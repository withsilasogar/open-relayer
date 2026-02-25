# Relayer Platform Validation & Testing Strategy

This document outlines a comprehensive approach to validate functionality, security, and operational readiness of the blockchain relayer platform.

---

## 1. Build & Static Analysis Verification

### ✅ Already Completed
- [x] `go build ./...` — All packages compile without errors
- [x] `go vet ./...` — No suspicious constructs detected
- [x] All migrations created with proper up/down pairs

### Next Steps
```bash
# Install and run additional static analysis
go install honnef.co/go/tools/cmd/staticcheck@latest
staticcheck ./...

# Check for security issues
go install github.com/securego/gosec/v2/cmd/gosec@latest
gosec -quiet ./...

# Dependency audit
go list -json -m all | nancy sleuth
```

---

## 2. Unit Testing Strategy

### Critical Components to Test

#### **A. EIP-712 Signature Validation** (`internal/chain/evm/eip712_test.go`)
```go
func TestHashForwardRequest(t *testing.T)
func TestVerifyForwardRequestSignature(t *testing.T)
func TestValidateForwardRequestSignature_Valid(t *testing.T)
func TestValidateForwardRequestSignature_Mismatch(t *testing.T)
func TestValidateForwardRequestSignature_InvalidSig(t *testing.T)
```

**Test Cases:**
- ✅ Valid signature from correct signer
- ❌ Valid signature from wrong address
- ❌ Malformed signature (wrong length)
- ❌ V value manipulation (27/28 vs 0/1)
- ✅ Domain separator changes with chainId/verifyingContract
- ✅ Nonce/gas/value changes invalidate signature

#### **B. Forwarder ABI Encoding** (`internal/chain/evm/forwarder_test.go`)
```go
func TestEncodeForwarderExecute(t *testing.T)
func TestABIRoundtrip(t *testing.T)
```

**Test Cases:**
- ✅ Encoded calldata matches Solidity expectation
- ✅ Decode-encode roundtrip preserves data
- ✅ Handles empty calldata
- ✅ Handles large calldata (>32KB)

#### **C. Relay Service Validation** (`internal/service/relay_service_test.go`)
```go
func TestSubmitRelay_EVMValidation(t *testing.T)
func TestSubmitRelay_MissingForwarder(t *testing.T)
func TestSubmitRelay_InvalidSignature(t *testing.T)
func TestSubmitRelay_SignatureMismatch(t *testing.T)
```

**Test Cases:**
- ❌ EVM chain with no forwarder configured → reject
- ❌ Invalid signature → reject
- ❌ Signature from different sender → reject
- ✅ Valid EIP-712 signature → accept and queue

#### **D. Nonce Manager** (`internal/chain/evm/nonce_test.go`)
```go
func TestNonceManager_AtomicIncrement(t *testing.T)
func TestNonceManager_ConcurrentAcquire(t *testing.T)
func TestNonceManager_RedisFallback(t *testing.T)
```

**Test Cases:**
- ✅ Concurrent nonce acquisition doesn't collide
- ✅ Redis failure falls back to chain query
- ✅ Nonce syncs from chain on first use

#### **E. Transaction Repository** (`internal/repository/transaction_repo_test.go`)
```go
func TestCreate_WithMetaTxSignature(t *testing.T)
func TestGetByID_LoadsSignature(t *testing.T)
```

**Test Cases:**
- ✅ `meta_tx_signature` and `forwarder_nonce` persist correctly
- ✅ Binary signature data roundtrips through PostgreSQL BYTEA

---

## 3. Integration Testing

### Test Environment Setup
```bash
# Start test dependencies
docker-compose -f docker-compose.test.yml up -d

# Run migrations
export DATABASE_URL="postgres://relayer:relayer@localhost:5432/relayer_test?sslmode=disable"
migrate -path migrations -database "$DATABASE_URL" up

# Generate encryption key
export ENCRYPTION_KEY=$(openssl rand -hex 32)
```

### **A. End-to-End Relay Flow (Sepolia Testnet)**

**Prerequisites:**
1. Deploy OpenZeppelin MinimalForwarder to Sepolia
2. Deploy a test contract that inherits `ERC2771Context`
3. Fund platform wallet with Sepolia ETH
4. Update `chains.forwarder_address` for Sepolia

**Test Script:** `test/e2e/relay_test.sh`
```bash
#!/bin/bash
set -e

# 1. Create tenant
TENANT_JSON=$(go run ./cmd/cli create-tenant "E2E Test" "test@example.com")
API_KEY=$(echo "$TENANT_JSON" | grep "API Key" | awk '{print $3}')

# 2. Create wallet for Sepolia (chain_id 11155111)
go run ./cmd/cli create-wallet 11155111

# 3. Sign EIP-712 ForwardRequest with ethers.js
node test/e2e/sign_forward_request.js > /tmp/signed_request.json

# 4. Submit relay via API
RELAY_RESPONSE=$(curl -X POST http://localhost:8080/v1/relay \
  -H "X-API-Key: $API_KEY" \
  -H "Content-Type: application/json" \
  -d @/tmp/signed_request.json)

TX_ID=$(echo "$RELAY_RESPONSE" | jq -r '.id')

# 5. Poll for confirmation
for i in {1..30}; do
  STATUS=$(curl -s http://localhost:8080/v1/transactions/$TX_ID \
    -H "X-API-Key: $API_KEY" | jq -r '.status')

  if [ "$STATUS" = "confirmed" ]; then
    echo "✅ Transaction confirmed!"
    exit 0
  fi

  echo "Status: $STATUS, waiting..."
  sleep 2
done

echo "❌ Transaction did not confirm within 60s"
exit 1
```

**JavaScript Signer:** `test/e2e/sign_forward_request.js`
```javascript
const { ethers } = require('ethers');

async function main() {
  const wallet = new ethers.Wallet(process.env.TEST_PRIVATE_KEY);

  const domain = {
    name: 'MinimalForwarder',
    version: '0.0.1',
    chainId: 11155111,
    verifyingContract: process.env.FORWARDER_ADDRESS,
  };

  const types = {
    ForwardRequest: [
      { name: 'from', type: 'address' },
      { name: 'to', type: 'address' },
      { name: 'value', type: 'uint256' },
      { name: 'gas', type: 'uint256' },
      { name: 'nonce', type: 'uint256' },
      { name: 'data', type: 'bytes' },
    ],
  };

  // Get nonce from forwarder
  const provider = new ethers.JsonRpcProvider(process.env.SEPOLIA_RPC_URL);
  const forwarder = new ethers.Contract(
    process.env.FORWARDER_ADDRESS,
    ['function getNonce(address owner) view returns (uint256)'],
    provider
  );
  const nonce = await forwarder.getNonce(wallet.address);

  const request = {
    from: wallet.address,
    to: process.env.TARGET_CONTRACT,
    value: 0,
    gas: 100000,
    nonce: Number(nonce),
    data: process.env.TARGET_CALLDATA, // e.g., "0x12345678..."
  };

  const signature = await wallet.signTypedData(domain, types, request);

  console.log(JSON.stringify({
    chain_id: 11155111,
    target: request.to,
    data: request.data,
    sender: request.from,
    signature: signature,
    gas: request.gas,
    nonce: Number(request.nonce),
  }));
}

main().catch(console.error);
```

### **B. Security Attack Vectors**

#### Attack 1: Signature Replay on Different Chain
**Test:** Submit same signature to Polygon that was signed for Sepolia
**Expected:** ❌ Rejected — domain separator includes chainId

```bash
# Sign for Sepolia (chainId 11155111)
SIGNATURE=$(node test/e2e/sign_forward_request.js --chain 11155111)

# Try to replay on Polygon (chainId 137)
curl -X POST http://localhost:8080/v1/relay \
  -H "X-API-Key: $API_KEY" \
  -d "{\"chain_id\": 137, \"signature\": \"$SIGNATURE\", ...}"

# Expected: 400 Bad Request - signature verification failed
```

#### Attack 2: Front-Running via Nonce Prediction
**Test:** Capture a valid signature, increment nonce, try to submit
**Expected:** ❌ Rejected — nonce mismatch invalidates signature

#### Attack 3: Signature from Different Sender
**Test:** User A signs, but declares sender = User B
**Expected:** ❌ Rejected — recovered address != declared sender

```bash
# Alice signs the ForwardRequest
ALICE_SIG=$(node test/e2e/sign_forward_request.js --signer $ALICE_KEY)

# Attacker submits with Bob's address as sender
curl -X POST http://localhost:8080/v1/relay \
  -d "{\"sender\": \"$BOB_ADDRESS\", \"signature\": \"$ALICE_SIG\", ...}"

# Expected: 400 Bad Request - signature mismatch
```

#### Attack 4: Forwarder Address Manipulation
**Test:** Deploy malicious forwarder, try to use it
**Expected:** ❌ Rejected — only registered forwarder addresses accepted

---

## 4. Operational Validation

### **A. Database Integrity**
```sql
-- Verify forwarder addresses are set for active EVM chains
SELECT chain_id, name, chain_type, forwarder_address
FROM chains
WHERE chain_type = 'evm' AND is_active = true;
-- Expected: All rows have non-null forwarder_address

-- Check signature storage
SELECT id, length(meta_tx_signature), forwarder_nonce
FROM transactions
WHERE meta_tx_signature IS NOT NULL
LIMIT 5;
-- Expected: Signatures are 65 bytes, nonces are non-negative
```

### **B. Nonce Consistency Check**
```sql
-- Compare DB nonce with on-chain nonce
SELECT w.address, w.nonce as db_nonce, c.chain_id
FROM wallets w
JOIN chains c ON w.chain_id = c.id
WHERE c.chain_type = 'evm' AND w.is_active = true;

-- Then query each address via eth_getTransactionCount
-- Verify db_nonce <= on_chain_nonce (accounting for pending txs)
```

### **C. Webhook Delivery**
```bash
# Start webhook receiver
node test/webhook_receiver.js &

# Register webhook
WEBHOOK_ID=$(curl -X POST http://localhost:8080/v1/webhooks \
  -H "X-API-Key: $API_KEY" \
  -d '{"url": "http://localhost:3000/webhook", "events": ["tx.confirmed"]}' \
  | jq -r '.id')

# Submit relay and wait for webhook
# Expected: webhook_receiver.js logs HMAC-verified payload
```

### **D. Billing Accuracy**
```sql
-- Verify usage records match confirmed transactions
SELECT t.id, t.status, u.id as usage_id
FROM transactions t
LEFT JOIN usage_records u ON t.id = u.transaction_id
WHERE t.status = 'confirmed';
-- Expected: Every confirmed tx has a usage_record

-- Check Stripe reporting
SELECT tenant_id, COUNT(*), SUM(quantity)
FROM usage_records
WHERE reported_to_stripe = false
GROUP BY tenant_id;
-- Expected: Unreported count decreases as usage_reporter runs
```

---

## 5. Security Hardening Checklist

### Cryptographic Security
- [ ] Private keys encrypted with AES-256-GCM (32-byte key)
- [ ] API keys hashed with bcrypt (cost ≥12)
- [ ] EIP-712 signature recovery uses libsecp256k1 (via go-ethereum)
- [ ] Domain separator includes all 4 fields (name, version, chainId, verifyingContract)
- [ ] Signature replay protection via nonce in signed message
- [ ] V value normalization (27/28 → 0/1) before ecrecover

### Input Validation
- [ ] All addresses validated with `common.IsHexAddress()`
- [ ] Signature length enforced (65 bytes)
- [ ] Hex strings validated before decoding
- [ ] Chain ID existence check before relay
- [ ] Forwarder address presence enforced for EVM chains

### Access Control
- [ ] API key required on all tenant endpoints
- [ ] Tenant ID scoped to API key (can't access other tenants)
- [ ] Rate limiting per tenant (Redis sliding window)
- [ ] Suspended tenants rejected (status check in middleware)

### Operational Security
- [ ] Database connection pooling with max_conns limit
- [ ] Redis connection timeout and retry
- [ ] Webhook HMAC signing (SHA256)
- [ ] Graceful shutdown for in-flight transactions
- [ ] Error messages don't leak internal state

---

## 6. Load & Performance Testing

### Stress Test: Concurrent Relays
```bash
# Apache Bench: 1000 requests, 50 concurrent
ab -n 1000 -c 50 -T 'application/json' \
  -H "X-API-Key: $API_KEY" \
  -p relay_payload.json \
  http://localhost:8080/v1/relay

# Verify:
# - No nonce collisions (check transactions.nonce for duplicates)
# - All requests queued successfully
# - Rate limiting kicks in appropriately
```

### Nonce Manager Atomicity
```bash
# Launch 100 concurrent goroutines each acquiring 10 nonces
go test -run TestNonceManager_RaceCondition -race -count=100

# Expected: 1000 unique nonces assigned, no gaps, no duplicates
```

---

## 7. Monitoring & Alerting Setup

### Key Metrics to Track
```
# Prometheus metrics (add to internal/handler/metrics.go)
relayer_relay_requests_total{chain, status}
relayer_signature_validation_failures_total{chain, reason}
relayer_nonce_conflicts_total{chain}
relayer_forwarder_missing_total{chain}
relayer_wallet_balance_wei{chain, address}
relayer_pending_transactions{chain}
relayer_stuck_transactions{chain}
relayer_webhook_failures_total{tenant}
relayer_stripe_report_failures_total
```

### Critical Alerts
1. **Low wallet balance** — `balance < 0.01 ETH`
2. **Nonce desync** — `db_nonce > on_chain_nonce + 50`
3. **Stuck transactions** — `pending > 5min for EVM`
4. **Signature validation spike** — `validation_failures > 10/min`
5. **Missing forwarder** — `forwarder_missing_total > 0`

---

## 8. Pre-Production Checklist

### Configuration
- [ ] All EVM chains have `forwarder_address` set
- [ ] All chains have valid `rpc_url` configured
- [ ] Encryption key is 32 bytes (64 hex chars)
- [ ] Stripe keys are production (not test mode)
- [ ] Database backups enabled
- [ ] Redis persistence configured (AOF or RDB)

### Deployment
- [ ] Migrations run successfully
- [ ] Seed data loaded (chains table)
- [ ] Platform wallets created and funded
- [ ] Health check returns 200 OK
- [ ] Worker processes start without errors
- [ ] Logs show structured JSON output

### Documentation
- [ ] API documentation with cURL examples
- [ ] Client SDK example (ethers.js signing)
- [ ] Forwarder deployment guide
- [ ] Incident response playbook
- [ ] Runbook for common operations

---

## Next Steps

1. **Immediate:** Write unit tests for EIP-712 validation
2. **This week:** Deploy to Sepolia testnet and run E2E tests
3. **Before launch:** Complete security audit of signature validation
4. **Post-launch:** Set up monitoring dashboard and alerts

The architecture is **production-ready** from a design perspective. The validation steps above will ensure it's **operationally secure** before handling real user funds.
