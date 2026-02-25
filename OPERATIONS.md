# Operations Guide — Blockchain Relayer Platform

Quick reference for deploying, monitoring, and operating the relayer platform.

---

## Pre-Production Deployment

### 1. Deploy MinimalForwarder Contracts

You **must** deploy OpenZeppelin's MinimalForwarder to each EVM chain before the relayer can work.

```solidity
// Using Foundry
forge create --rpc-url $RPC_URL \
  --private-key $DEPLOYER_KEY \
  lib/openzeppelin-contracts/contracts/metatx/MinimalForwarder.sol:MinimalForwarder

// Or using Hardhat
npx hardhat run scripts/deploy-forwarder.js --network sepolia

// Store the deployed address — you'll need it below
```

**Chains requiring forwarder deployment:**
- Ethereum (chainId 1)
- Polygon (chainId 137)
- Base (chainId 8453)
- Arbitrum (chainId 42161)
- BSC (chainId 56)
- Sepolia (chainId 11155111)

### 2. Configure Environment

```bash
# Generate encryption key (32 bytes = 64 hex chars)
make gen-key

# Create .env from template
cp .env.example .env

# Fill in required values
vim .env
```

**Required values:**
```bash
DATABASE_URL=postgres://user:pass@host:5432/relayer?sslmode=require
REDIS_URL=redis://host:6379
ENCRYPTION_KEY=<64-hex-chars-from-gen-key>
STRIPE_SECRET_KEY=sk_live_...
STRIPE_WEBHOOK_SECRET=whsec_...
STRIPE_PRICE_ID=price_...  # Create a metered price in Stripe dashboard
```

### 3. Database Setup

```bash
# Start PostgreSQL + Redis
docker compose up -d postgres redis

# Install golang-migrate
go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest

# Run migrations
make migrate

# Verify
psql $DATABASE_URL -c "\dt"
# Expected: 8 tables (tenants, api_keys, chains, wallets, transactions, usage_records, webhook_endpoints, webhook_deliveries)
```

### 4. Configure Chains & Wallets

```bash
# Update RPC URLs for chains you'll support
psql $DATABASE_URL <<SQL
UPDATE chains SET rpc_url = 'https://mainnet.infura.io/v3/YOUR_KEY' WHERE chain_id = 1;
UPDATE chains SET rpc_url = 'https://polygon-rpc.com' WHERE chain_id = 137;
UPDATE chains SET rpc_url = 'https://sepolia.infura.io/v3/YOUR_KEY' WHERE chain_id = 11155111;
SQL

# Set forwarder addresses (from step 1)
psql $DATABASE_URL <<SQL
UPDATE chains SET forwarder_address = '0x...' WHERE chain_id = 1;
UPDATE chains SET forwarder_address = '0x...' WHERE chain_id = 137;
UPDATE chains SET forwarder_address = '0x...' WHERE chain_id = 11155111;
SQL

# Create platform wallets
go run ./cmd/cli create-wallet 1         # Ethereum
go run ./cmd/cli create-wallet 137       # Polygon
go run ./cmd/cli create-wallet 11155111  # Sepolia

# Fund wallets with native tokens
# Transfer ETH to the addresses printed above
```

### 5. Start Services

```bash
# Option A: Docker Compose
docker compose up -d --build

# Option B: Local binaries
make build
./bin/api &
./bin/worker &

# Verify health
curl http://localhost:8080/v1/health
# Expected: {"status":"healthy","checks":{"postgres":"ok","redis":"ok"},...}
```

---

## Creating Your First Tenant

```bash
# Create tenant
go run ./cmd/cli create-tenant "Acme Corp" "billing@acme.com"

# Output:
# Tenant created:
#   ID:    123e4567-e89b-12d3-a456-426614174000
#   Name:  Acme Corp
#   Email: billing@acme.com
#
# API Key (save this, it won't be shown again):
#   rl_live_a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0

# Create Stripe subscription
go run ./cmd/cli create-subscription 123e4567-e89b-12d3-a456-426614174000
```

---

## Client Integration Guide

Your customers need to:

### 1. Deploy ERC-2771 Compatible Contracts

```solidity
// SPDX-License-Identifier: MIT
pragma solidity ^0.8.0;

import "@openzeppelin/contracts/metatx/ERC2771Context.sol";

contract MyContract is ERC2771Context {
    constructor(address trustedForwarder)
        ERC2771Context(trustedForwarder)
    {}

    function doSomething() public {
        address user = _msgSender(); // Gets real sender via forwarder
        // ... your logic
    }
}
```

### 2. Sign & Submit Meta-Transactions

```javascript
// Client-side (ethers.js)
const { ethers } = require('ethers');

async function relayTransaction(wallet, targetContract, calldata) {
  // 1. Get forwarder nonce
  const forwarder = new ethers.Contract(FORWARDER_ADDRESS, [
    'function getNonce(address owner) view returns (uint256)'
  ], provider);

  const nonce = await forwarder.getNonce(wallet.address);

  // 2. Build EIP-712 typed data
  const domain = {
    name: 'MinimalForwarder',
    version: '0.0.1',
    chainId: 137, // Polygon
    verifyingContract: FORWARDER_ADDRESS,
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

  const request = {
    from: wallet.address,
    to: targetContract,
    value: 0,
    gas: 150000,
    nonce: Number(nonce),
    data: calldata,
  };

  // 3. Sign
  const signature = await wallet.signTypedData(domain, types, request);

  // 4. Submit to relayer API
  const response = await fetch('https://api.yourrelayer.com/v1/relay', {
    method: 'POST',
    headers: {
      'X-API-Key': YOUR_API_KEY,
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({
      chain_id: 137,
      target: targetContract,
      data: calldata,
      sender: wallet.address,
      signature: signature,
      gas: 150000,
      nonce: Number(nonce),
    }),
  });

  const { id, status } = await response.json();
  console.log(`Transaction queued: ${id}, status: ${status}`);

  // 5. Poll for confirmation
  const pollStatus = async () => {
    const res = await fetch(`https://api.yourrelayer.com/v1/transactions/${id}`, {
      headers: { 'X-API-Key': YOUR_API_KEY },
    });
    const tx = await res.json();
    return tx.status;
  };

  // Wait for confirmation
  while (true) {
    const status = await pollStatus();
    if (status === 'confirmed') {
      console.log('Transaction confirmed!');
      break;
    } else if (status === 'failed') {
      throw new Error('Transaction failed');
    }
    await new Promise(r => setTimeout(r, 3000));
  }
}
```

---

## Monitoring & Alerts

### Key Queries

```sql
-- Check wallet balances (run every 5 min)
SELECT c.name, w.address, w.balance_wei, c.native_currency
FROM wallets w
JOIN chains c ON w.chain_id = c.id
WHERE w.is_active = true
ORDER BY w.balance_wei ASC;

-- Pending transactions by chain
SELECT c.name, COUNT(*), MAX(t.submitted_at) as oldest_pending
FROM transactions t
JOIN chains c ON t.chain_id = c.id
WHERE t.status = 'pending'
GROUP BY c.name;

-- Usage reporting lag
SELECT COUNT(*), MAX(created_at) as oldest_unreported
FROM usage_records
WHERE reported_to_stripe = false;

-- Failed relay attempts
SELECT DATE(created_at), COUNT(*)
FROM transactions
WHERE status = 'failed'
GROUP BY DATE(created_at)
ORDER BY DATE(created_at) DESC
LIMIT 7;
```

### Critical Alerts

**Wallet Balance Alert:**
```bash
# Check every 5 minutes
BALANCE=$(psql $DATABASE_URL -t -c "
  SELECT MIN(balance_wei::numeric / 1e18)
  FROM wallets w
  JOIN chains c ON w.chain_id = c.id
  WHERE c.chain_type = 'evm' AND w.is_active = true
")

if (( $(echo "$BALANCE < 0.01" | bc -l) )); then
  echo "ALERT: Wallet balance below 0.01 ETH!"
  # Send to PagerDuty/Slack
fi
```

---

## Incident Response

### Stuck Transactions

**Symptom:** Transactions stuck in `pending` for >10 minutes

**Diagnosis:**
```sql
SELECT id, tx_hash, nonce, gas_price, submitted_at, EXTRACT(EPOCH FROM (now() - submitted_at)) as age_seconds
FROM transactions
WHERE status = 'pending' AND submitted_at < now() - interval '10 minutes';
```

**Resolution:**
1. Check if transaction is actually pending on-chain via block explorer
2. If dropped: tx_reaper will resubmit automatically
3. If stuck due to low gas: manually speed up via `SubmitSpeedUp` (future enhancement)

### Nonce Desync

**Symptom:** "nonce too low" errors in logs

**Diagnosis:**
```bash
# Compare DB nonce with on-chain
WALLET_ADDR="0x..."
DB_NONCE=$(psql $DATABASE_URL -t -c "SELECT nonce FROM wallets WHERE address = '$WALLET_ADDR'")
CHAIN_NONCE=$(cast nonce $WALLET_ADDR --rpc-url $RPC_URL)

echo "DB: $DB_NONCE, Chain: $CHAIN_NONCE"
```

**Resolution:**
```go
// Add to internal/chain/evm/nonce.go and call via CLI
nm.ResetNonce(ctx, walletAddress)
```

### Forwarder Not Configured

**Symptom:** Relays rejected with "no trusted forwarder configured"

**Resolution:**
```sql
-- Check which chains are missing forwarders
SELECT chain_id, name, forwarder_address
FROM chains
WHERE chain_type = 'evm' AND is_active = true;

-- Update with deployed forwarder address
UPDATE chains SET forwarder_address = '0x...' WHERE chain_id = 137;
```

---

## Testing Checklist

Before going live, validate:

- [ ] **Security:** Run `./test/security_check.sh` — all checks pass
- [ ] **Build:** Run `./test/smoke_test.sh` — builds compile, tests pass
- [ ] **E2E:** Submit a real meta-tx on Sepolia testnet, verify confirmation
- [ ] **Signature:** Test with invalid signature → expect 400 rejection
- [ ] **Nonces:** Submit 10 concurrent relays, verify no nonce collisions
- [ ] **Webhooks:** Register webhook, confirm delivery after tx confirms
- [ ] **Billing:** Verify Stripe usage records appear after relays
- [ ] **Monitoring:** Set up dashboard for pending tx count, wallet balances

---

## Production Hardening

### Database
- Enable WAL archiving for point-in-time recovery
- Set up read replicas for /v1/transactions queries
- Monitor connection pool usage

### Redis
- Enable AOF persistence (`appendonly yes`)
- Set maxmemory policy (`maxmemory-policy allkeys-lru`)
- Monitor memory usage

### Wallets
- Use hardware wallets or KMS for hot wallet key generation
- Implement multi-sig for wallet funding
- Set up auto-refill when balance drops below threshold

### Observability
- Structured JSON logs to centralized logging (DataDog, Grafana Loki)
- Prometheus metrics on /metrics endpoint
- Distributed tracing (OpenTelemetry) for relay request flow
