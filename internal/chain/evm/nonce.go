package evm

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/redis/go-redis/v9"
)

// NonceManager manages nonces for EVM wallets using Redis for atomic operations
// with chain sync as fallback.
type NonceManager struct {
	client *Client
	redis  *redis.Client
	logger *slog.Logger
	mu     sync.Mutex
}

func NewNonceManager(client *Client, rdb *redis.Client, logger *slog.Logger) *NonceManager {
	return &NonceManager{
		client: client,
		redis:  rdb,
		logger: logger,
	}
}

func (nm *NonceManager) nonceKey(address string) string {
	return fmt.Sprintf("nonce:%s:%s", nm.client.chainID.String(), address)
}

// AcquireNonce returns the next nonce for the given address.
// Uses Redis INCR for atomic allocation. On Redis miss, syncs from chain.
func (nm *NonceManager) AcquireNonce(ctx context.Context, address string) (uint64, error) {
	key := nm.nonceKey(address)

	// Try Redis increment
	exists, err := nm.redis.Exists(ctx, key).Result()
	if err != nil {
		nm.logger.Warn("redis exists check failed, falling back to chain", "error", err)
		return nm.syncFromChain(ctx, address)
	}

	if exists == 0 {
		// Key doesn't exist, sync from chain first
		nonce, err := nm.syncFromChain(ctx, address)
		if err != nil {
			return 0, err
		}
		return nonce, nil
	}

	// Atomically increment and return the previous value
	val, err := nm.redis.Incr(ctx, key).Result()
	if err != nil {
		nm.logger.Warn("redis incr failed, falling back to chain", "error", err)
		return nm.syncFromChain(ctx, address)
	}

	return uint64(val - 1), nil
}

// syncFromChain fetches the current nonce from the chain and sets it in Redis.
func (nm *NonceManager) syncFromChain(ctx context.Context, address string) (uint64, error) {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	addr := common.HexToAddress(address)
	nonce, err := nm.client.eth.PendingNonceAt(ctx, addr)
	if err != nil {
		return 0, fmt.Errorf("get pending nonce from chain: %w", err)
	}

	key := nm.nonceKey(address)
	// Set the nonce + 1 in Redis (so next INCR returns nonce + 1)
	if err := nm.redis.Set(ctx, key, int64(nonce+1), 0).Err(); err != nil {
		nm.logger.Warn("failed to set nonce in redis", "error", err)
	}

	nm.logger.Info("synced nonce from chain", "address", address, "nonce", nonce)
	return nonce, nil
}

// ResetNonce forces a re-sync from chain. Call this when a nonce gap is detected.
func (nm *NonceManager) ResetNonce(ctx context.Context, address string) error {
	key := nm.nonceKey(address)
	nm.redis.Del(ctx, key)
	_, err := nm.syncFromChain(ctx, address)
	return err
}
