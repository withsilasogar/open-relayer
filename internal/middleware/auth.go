package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/repository"
)

type contextKey string

const tenantContextKey contextKey = "tenant"

// TenantFromContext extracts the tenant from the request context.
func TenantFromContext(ctx context.Context) *models.Tenant {
	t, _ := ctx.Value(tenantContextKey).(*models.Tenant)
	return t
}

// Auth middleware validates API keys and injects tenant into context.
type Auth struct {
	apiKeyRepo *repository.APIKeyRepository
	tenantRepo *repository.TenantRepository
	redis      *redis.Client
	logger     *slog.Logger
}

func NewAuth(
	apiKeyRepo *repository.APIKeyRepository,
	tenantRepo *repository.TenantRepository,
	rdb *redis.Client,
	logger *slog.Logger,
) *Auth {
	return &Auth{
		apiKeyRepo: apiKeyRepo,
		tenantRepo: tenantRepo,
		redis:      rdb,
		logger:     logger,
	}
}

func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKey := r.Header.Get("X-API-Key")
		if apiKey == "" {
			// Also check Authorization: Bearer
			auth := r.Header.Get("Authorization")
			if strings.HasPrefix(auth, "Bearer ") {
				apiKey = strings.TrimPrefix(auth, "Bearer ")
			}
		}

		if apiKey == "" {
			http.Error(w, `{"error":"missing api key"}`, http.StatusUnauthorized)
			return
		}

		// Extract prefix for lookup
		prefix := apiKey
		if len(prefix) > 12 {
			prefix = prefix[:12]
		}

		// Check Redis cache first
		cachedTenantID, err := a.redis.Get(r.Context(), "auth:"+apiKey).Result()
		if err == nil {
			tenantID, err := uuid.Parse(cachedTenantID)
			if err == nil {
				tenant, err := a.tenantRepo.GetByID(r.Context(), tenantID)
				if err == nil && tenant.Status == models.TenantStatusActive {
					ctx := context.WithValue(r.Context(), tenantContextKey, tenant)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}
		}

		// Lookup by prefix in DB
		keys, err := a.apiKeyRepo.GetByPrefix(r.Context(), prefix)
		if err != nil || len(keys) == 0 {
			http.Error(w, `{"error":"invalid api key"}`, http.StatusUnauthorized)
			return
		}

		// Verify against bcrypt hash
		var matchedKey *models.APIKey
		for i := range keys {
			if err := bcrypt.CompareHashAndPassword([]byte(keys[i].KeyHash), []byte(apiKey)); err == nil {
				matchedKey = &keys[i]
				break
			}
		}

		if matchedKey == nil {
			http.Error(w, `{"error":"invalid api key"}`, http.StatusUnauthorized)
			return
		}

		// Get tenant
		tenant, err := a.tenantRepo.GetByID(r.Context(), matchedKey.TenantID)
		if err != nil {
			http.Error(w, `{"error":"tenant not found"}`, http.StatusUnauthorized)
			return
		}

		if tenant.Status != models.TenantStatusActive {
			http.Error(w, `{"error":"tenant suspended"}`, http.StatusForbidden)
			return
		}

		// Cache in Redis for 5 minutes
		a.redis.Set(r.Context(), "auth:"+apiKey, tenant.ID.String(), 5*time.Minute)

		// Update last used (fire and forget)
		go func() {
			_ = a.apiKeyRepo.UpdateLastUsed(context.Background(), matchedKey.ID)
		}()

		ctx := context.WithValue(r.Context(), tenantContextKey, tenant)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
