package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rev/relayer/internal/config"
)

// SenderRateLimiter enforces per-sender-address rate limits to prevent
// a single address from monopolizing a tenant's quota or griefing the relayer.
type SenderRateLimiter struct {
	redis    *redis.Client
	security config.SecurityConfig
}

func NewSenderRateLimiter(rdb *redis.Client, security config.SecurityConfig) *SenderRateLimiter {
	return &SenderRateLimiter{redis: rdb, security: security}
}

func (sl *SenderRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only applies to relay endpoint
		if r.URL.Path != "/v1/relay" || r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}

		// We'll extract sender from the parsed body downstream.
		// At this layer, we check X-Sender-Address header if provided,
		// which the relay handler can also set for us.
		sender := strings.ToLower(r.Header.Get("X-Sender-Address"))
		if sender == "" {
			// Can't enforce per-sender limit without the address; let the
			// service layer handle the full validation.
			next.ServeHTTP(w, r)
			return
		}

		// Check global blocklist
		if sl.security.BlockedSenders[sender] {
			http.Error(w, `{"error":"sender address is blocked"}`, http.StatusForbidden)
			return
		}

		limit := sl.security.SenderRateLimit
		if limit <= 0 {
			next.ServeHTTP(w, r)
			return
		}

		key := fmt.Sprintf("sender_rl:%s", sender)
		now := time.Now().Unix()
		windowStart := now - 60 // 1-minute sliding window

		pipe := sl.redis.Pipeline()
		pipe.ZRemRangeByScore(r.Context(), key, "0", strconv.FormatInt(windowStart, 10))
		countCmd := pipe.ZCard(r.Context(), key)
		pipe.ZAdd(r.Context(), key, redis.Z{Score: float64(now), Member: float64(now)})
		pipe.Expire(r.Context(), key, 2*time.Minute)

		_, err := pipe.Exec(r.Context())
		if err != nil {
			if sl.security.RateLimitFailClosed {
				http.Error(w, `{"error":"rate limit service unavailable"}`, http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
			return
		}

		count := countCmd.Val()
		if count >= limit {
			w.Header().Set("X-Sender-RateLimit-Limit", strconv.FormatInt(limit, 10))
			w.Header().Set("X-Sender-RateLimit-Remaining", "0")
			w.Header().Set("Retry-After", "60")
			http.Error(w, `{"error":"sender rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}
