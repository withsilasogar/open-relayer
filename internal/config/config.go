package config

import (
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port                string
	DatabaseURL         string
	RedisURL            string
	EncryptionKey       []byte
	StripeSecretKey     string
	StripeWebhookSecret string
	StripePriceID       string
	LogLevel            string
	Environment         string

	// Security settings
	Security SecurityConfig
}

// SecurityConfig holds all anti-griefing and gas safety parameters.
type SecurityConfig struct {
	// MaxGasLimit is the absolute ceiling for gas on any single transaction.
	// Transactions requesting more than this are rejected pre-queue.
	MaxGasLimit uint64

	// MaxCalldataBytes is the maximum size of user-provided calldata.
	MaxCalldataBytes int

	// MaxRequestBodyBytes caps the HTTP request body size at the middleware level.
	MaxRequestBodyBytes int64

	// SenderRateLimit is the max relay requests per sender address per minute.
	SenderRateLimit int64

	// SpeedUpMaxMultiplier caps cumulative gas price bumps (e.g., 3 = 3x original).
	SpeedUpMaxMultiplier int64

	// SimulateBeforeSubmit enables forwarder.verify() dry-run via eth_call
	// before broadcasting the real transaction.
	SimulateBeforeSubmit bool

	// RateLimitFailClosed controls whether rate limiting blocks requests
	// when Redis is unavailable (true) vs allowing them through (false).
	RateLimitFailClosed bool

	// BillFailedTransactions controls whether on-chain reverts create usage records.
	BillFailedTransactions bool

	// BlockedSenders is a list of sender addresses that are globally blocked.
	BlockedSenders map[string]bool
}

func Load() (*Config, error) {
	encKeyHex := getEnv("ENCRYPTION_KEY", "")
	if encKeyHex == "" {
		return nil, fmt.Errorf("ENCRYPTION_KEY is required")
	}
	encKey, err := hex.DecodeString(encKeyHex)
	if err != nil {
		return nil, fmt.Errorf("ENCRYPTION_KEY must be valid hex: %w", err)
	}
	if len(encKey) != 32 {
		return nil, fmt.Errorf("ENCRYPTION_KEY must be 32 bytes (64 hex chars)")
	}

	dbURL := getEnv("DATABASE_URL", "")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	stripeKey := getEnv("STRIPE_SECRET_KEY", "")
	if stripeKey == "" {
		return nil, fmt.Errorf("STRIPE_SECRET_KEY is required")
	}

	// Parse blocked senders
	blockedSenders := make(map[string]bool)
	if raw := getEnv("BLOCKED_SENDERS", ""); raw != "" {
		for _, addr := range strings.Split(raw, ",") {
			addr = strings.TrimSpace(strings.ToLower(addr))
			if addr != "" {
				blockedSenders[addr] = true
			}
		}
	}

	return &Config{
		Port:                getEnv("PORT", "8080"),
		DatabaseURL:         dbURL,
		RedisURL:            getEnv("REDIS_URL", "redis://localhost:6379"),
		EncryptionKey:       encKey,
		StripeSecretKey:     stripeKey,
		StripeWebhookSecret: getEnv("STRIPE_WEBHOOK_SECRET", ""),
		StripePriceID:       getEnv("STRIPE_PRICE_ID", ""),
		LogLevel:            getEnv("LOG_LEVEL", "info"),
		Environment:         getEnv("ENVIRONMENT", "development"),
		Security: SecurityConfig{
			MaxGasLimit:            getEnvUint64("MAX_GAS_LIMIT", 10_000_000),
			MaxCalldataBytes:       getEnvInt("MAX_CALLDATA_BYTES", 128*1024), // 128 KB
			MaxRequestBodyBytes:    getEnvInt64("MAX_REQUEST_BODY_BYTES", 256*1024),
			SenderRateLimit:        getEnvInt64("SENDER_RATE_LIMIT", 30), // 30 per minute per sender
			SpeedUpMaxMultiplier:   getEnvInt64("SPEEDUP_MAX_MULTIPLIER", 3),
			SimulateBeforeSubmit:   getEnvBool("SIMULATE_BEFORE_SUBMIT", true),
			RateLimitFailClosed:    getEnvBool("RATE_LIMIT_FAIL_CLOSED", true),
			BillFailedTransactions: getEnvBool("BILL_FAILED_TRANSACTIONS", true),
			BlockedSenders:         blockedSenders,
		},
	}, nil
}

func (c *Config) PortInt() int {
	p, _ := strconv.Atoi(c.Port)
	if p == 0 {
		return 8080
	}
	return p
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.ParseInt(v, 10, 64); err == nil {
			return i
		}
	}
	return fallback
}

func getEnvUint64(key string, fallback uint64) uint64 {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.ParseUint(v, 10, 64); err == nil {
			return i
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}
