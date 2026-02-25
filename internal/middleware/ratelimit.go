package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// RateLimiter implements per-tenant sliding window rate limiting using Redis.
type RateLimiter struct {
	redis *redis.Client
}

func NewRateLimiter(rdb *redis.Client) *RateLimiter {
	return &RateLimiter{redis: rdb}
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
			// On Redis failure, allow the request through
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
