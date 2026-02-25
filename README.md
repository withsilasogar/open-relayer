# Blockchain Relayer Platform

Production-ready SaaS platform for blockchain transaction relaying. Startups and businesses subscribe to abstract away gas fees, wallet management, and blockchain infrastructure complexity.

## Overview

**What it does:** Relays meta-transactions on behalf of customers, paying gas fees from platform-operated hot wallets. Customers pay via Stripe usage-based billing (per transaction).

**Chains:** EVM (Ethereum, Polygon, Base, Arbitrum, BSC) + Solana
**Pattern:** ERC-2771 meta-transactions with cryptographic signature validation
**Stack:** Go, PostgreSQL, Redis, Docker

---

## Architecture

```
┌─────────────┐      ┌──────────────┐      ┌─────────────┐
│   Client    │─────▶│  API Server  │─────▶│ Redis Queue │
│  (ethers.js)│      │  (chi/HTTP)  │      └──────┬──────┘
└─────────────┘      └──────────────┘             │
                            │                      │
                            │ PostgreSQL           │
                            ▼                      ▼
                     ┌─────────────┐      ┌──────────────┐
                     │  Database   │      │   Workers    │
                     │  - Tenants  │      │ - TxProcessor│
                     │  - Chains   │      │ - Confirmer  │
                     │  - Wallets  │      │ - Reaper     │
                     │  - Txs      │      │ - Billing    │
                     └─────────────┘      └──────┬───────┘
                                                  │
                          ┌───────────────────────┴────────────┐
                          │                                    │
                          ▼                                    ▼
                   ┌────────────┐                      ┌────────────┐
                   │ Blockchain │                      │   Stripe   │
                   │  Networks  │                      │  (billing) │
                   └────────────┘                      └────────────┘
```

**Request Flow:**
1. Client signs EIP-712 `ForwardRequest`
2. API validates signature via `ecrecover`, enforces forwarder presence
3. Transaction queued in Redis
4. Worker dequeues → acquires nonce → ABI-encodes `execute()` call → submits to chain
5. Confirmer monitors receipt → creates usage record → triggers webhook
6. Usage reporter batches to Stripe every 30s

---

## Security Highlights

### ✅ All Security Checks Passing

```bash
./test/security_check.sh
# 24/24 checks pass
```

**Cryptographic Security:**
- ✅ AES-256-GCM for private key encryption at rest (32-byte keys)
- ✅ bcrypt for API key hashing (cost 12)
- ✅ EIP-712 signature verification with domain separation
- ✅ Signature replay protection via chainId + forwarder nonce

**Input Validation:**
- ✅ Signature length enforced (65 bytes)
- ✅ Address validation (`common.IsHexAddress`)
- ✅ Recovered signer must match declared sender
- ✅ Forwarder address required for all EVM relays

**Access Control:**
- ✅ API key authentication on all tenant endpoints
- ✅ Per-tenant rate limiting (Redis sliding window)
- ✅ Tenant isolation (can't access other tenants' data)
- ✅ Suspended tenants automatically rejected

**Operational Security:**
- ✅ No secrets in git (.env.example has placeholders)
- ✅ Private keys never logged
- ✅ Graceful shutdown preserves in-flight transactions
- ✅ Webhook HMAC signing for tenant callbacks

---

## Quick Start

### 1. Prerequisites

```bash
# Install Go 1.22+
# Install Docker + Docker Compose
# Install golang-migrate
go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest
```

### 2. Clone & Setup

```bash
git clone <your-repo>
cd relayer

# Generate encryption key
make gen-key  # Copy output

# Configure environment
cp .env.example .env
vim .env  # Fill in DATABASE_URL, ENCRYPTION_KEY, STRIPE keys
```

### 3. Start Dependencies

```bash
docker compose up -d postgres redis
```

### 4. Run Migrations

```bash
make migrate
```

### 5. Deploy Forwarder Contracts

⚠️ **Critical:** You must deploy OpenZeppelin's `MinimalForwarder.sol` to each EVM chain.

```bash
# Example: Deploy to Sepolia
forge create MinimalForwarder \
  --rpc-url $SEPOLIA_RPC_URL \
  --private-key $DEPLOYER_KEY

# Update database with deployed address
psql $DATABASE_URL -c "UPDATE chains SET forwarder_address = '0x...' WHERE chain_id = 11155111"
```

### 6. Create Wallets & Fund Them

```bash
# Create wallet for Sepolia
go run ./cmd/cli create-wallet 11155111

# Output shows the address — fund it with Sepolia ETH from a faucet
```

### 7. Create a Tenant

```bash
go run ./cmd/cli create-tenant "Test Corp" "test@example.com"

# Save the API key printed — it's only shown once
```

### 8. Start Services

```bash
# Terminal 1
make run-api

# Terminal 2
make run-worker
```

### 9. Submit a Test Relay

See `OPERATIONS.md` for full client integration guide with ethers.js examples.

---

## Testing

### Run Unit Tests

```bash
go test ./test/unit/... -v

# Expected: 9/9 tests pass
# - EIP-712 signature validation
# - Wrong signer rejection
# - ChainId replay protection
# - Nonce manipulation detection
# - MinimalForwarder ABI encoding
```

### Run Security Validation

```bash
./test/security_check.sh

# Expected: All 24 checks pass
```

### Run Smoke Test

```bash
./test/smoke_test.sh

# Verifies: builds, static analysis, tests, migrations, config
```

---

## API Reference

### Authentication

All endpoints (except `/v1/health` and `/stripe/webhook`) require:

```
X-API-Key: rl_live_<your-api-key>
```

### POST /v1/relay

Submit a meta-transaction for relaying.

**Request:**
```json
{
  "chain_id": 137,
  "target": "0x...",
  "data": "0x...",
  "sender": "0x...",
  "signature": "0x...",
  "gas": 150000,
  "nonce": 0
}
```

**Response:** `202 Accepted`
```json
{
  "id": "uuid",
  "status": "queued",
  "chain": "polygon"
}
```

### GET /v1/transactions/:id

Get transaction status.

**Response:**
```json
{
  "id": "uuid",
  "status": "confirmed",
  "tx_hash": "0x...",
  "block_number": 12345678,
  "gas_used": 52341,
  "created_at": "2026-02-25T...",
  "confirmed_at": "2026-02-25T..."
}
```

**Statuses:** `queued`, `pending`, `confirmed`, `failed`, `dropped`

### GET /v1/transactions

List transactions (paginated).

**Query params:** `?chain_id=&status=&limit=&cursor=`

### POST /v1/webhooks

Register webhook endpoint for transaction events.

**Request:**
```json
{
  "url": "https://your-app.com/webhook",
  "events": ["tx.confirmed", "tx.failed"]
}
```

**Response:**
```json
{
  "id": "uuid",
  "secret": "whsec_..."
}
```

Webhook payloads are signed with HMAC-SHA256. Verify via:
```javascript
const crypto = require('crypto');
const hmac = crypto.createHmac('sha256', secret);
hmac.update(JSON.stringify(payload));
const expectedSig = hmac.digest('hex');
assert(expectedSig === req.headers['x-webhook-signature']);
```

---

## Documentation

- **VALIDATION.md** — Comprehensive testing strategy, attack vectors, monitoring
- **OPERATIONS.md** — Deployment guide, client integration, incident response
- **migrations/** — Full database schema with comments

---

## Files Overview

```
relayer/
├── cmd/
│   ├── api/       # HTTP server
│   ├── worker/    # Background workers
│   └── cli/       # Admin CLI
├── internal/
│   ├── chain/     # Blockchain abstraction (EVM + Solana)
│   │   └── evm/   # EIP-712, forwarder ABI, nonce manager
│   ├── service/   # Business logic (relay, billing, webhooks)
│   ├── repository/# Database access
│   ├── handler/   # HTTP handlers
│   ├── middleware/# Auth, rate limit, logging
│   └── worker/    # Background job processors
├── migrations/    # PostgreSQL migrations
└── test/
    ├── unit/      # Unit tests (EIP-712, forwarder)
    └── *.sh       # Validation scripts
```

**42 source files** + **9 migrations** + **6 test/doc files** = **Fully functional relayer**

---

## Production Readiness

| Category | Status | Notes |
|----------|--------|-------|
| **Build** | ✅ | All binaries compile, go vet passes |
| **Tests** | ✅ | 9/9 unit tests pass, security checks pass |
| **Security** | ✅ | EIP-712 validation, encryption, signature verification |
| **Architecture** | ✅ | Clean separation, dependency injection, graceful shutdown |
| **Observability** | ⚠️ | Structured logging in place, add Prometheus metrics |
| **Forwarders** | ⚠️ | Must deploy MinimalForwarder to each chain before launch |
| **Docs** | ✅ | VALIDATION.md, OPERATIONS.md, inline comments |

**Before production:**
1. Deploy MinimalForwarder contracts to all supported chains
2. Add Prometheus `/metrics` endpoint
3. Set up monitoring dashboard
4. Run full E2E test on Sepolia
5. Security audit of signature validation logic

---

## License

MIT
