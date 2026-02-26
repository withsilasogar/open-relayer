package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rev/relayer/internal/config"
)

// RateLimiter implements per-tenant sliding window rate limiting using Redis,
// with an in-memory fallback when Redis is unavailable.
type RateLimiter struct {
	redis     *redis.Client
	security  config.SecurityConfig
	mu        sync.Mutex
	fallback  map[string]*memoryBucket // tenant -> bucket
}

// memoryBucket is a simple token-bucket used when Redis is down.
type memoryBucket struct {
	tokens    int64
	lastReset time.Time
}

func NewRateLimiter(rdb *redis.Client, security config.SecurityConfig) *RateLimiter {
	return &RateLimiter{
		redis:    rdb,
		security: security,
		fallback: make(map[string]*memoryBucket),
	}
}

func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenant := TenantFromContext(r.Context())
		if tenant == nil {
			next.ServeHTTP(w, r)
			return
		}

		key := fmt.Sprintf("ratelimit:%s", tenant.ID.String())
		now := time.Now().Unix()
		windowStart := now - 1 // 1-second window

		pipe := rl.redis.Pipeline()
		// Remove old entries
		pipe.ZRemRangeByScore(r.Context(), key, "0", strconv.FormatInt(windowStart, 10))
		// Count current entries
		countCmd := pipe.ZCard(r.Context(), key)
		// Add current request
		pipe.ZAdd(r.Context(), key, redis.Z{Score: float64(now), Member: float64(now)})
		// Set expiry
		pipe.Expire(r.Context(), key, 2*time.Second)

		_, err := pipe.Exec(r.Context())
		if err != nil {
			// Redis is down — use fail-closed or in-memory fallback
			if rl.security.RateLimitFailClosed {
				if !rl.checkMemoryFallback(tenant.ID.String(), int64(tenant.RateLimit)) {
					http.Error(w, `{"error":"rate limit exceeded (degraded mode)"}`, http.StatusTooManyRequests)
					return
				}
			}
			next.ServeHTTP(w, r)
			return
		}

		count := countCmd.Val()
		limit := int64(tenant.RateLimit)

		if count >= limit {
			w.Header().Set("X-RateLimit-Limit", strconv.FormatInt(limit, 10))
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("Retry-After", "1")
			http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}

		w.Header().Set("X-RateLimit-Limit", strconv.FormatInt(limit, 10))
		w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(limit-count-1, 10))

		next.ServeHTTP(w, r)
	})
}

// checkMemoryFallback implements a simple per-second token bucket in memory.
// Returns true if the request should be allowed.
func (rl *RateLimiter) checkMemoryFallback(tenantID string, limit int64) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	bucket, ok := rl.fallback[tenantID]
	if !ok || now.Sub(bucket.lastReset) > time.Second {
		rl.fallback[tenantID] = &memoryBucket{
			tokens:    1,
			lastReset: now,
		}
		return true
	}

	bucket.tokens++
	return bucket.tokens <= limit
}
