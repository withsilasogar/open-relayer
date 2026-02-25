package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/repository"
)

type TenantService struct {
	tenantRepo *repository.TenantRepository
	apiKeyRepo *repository.APIKeyRepository
	logger     *slog.Logger
}

func NewTenantService(
	tenantRepo *repository.TenantRepository,
	apiKeyRepo *repository.APIKeyRepository,
	logger *slog.Logger,
) *TenantService {
	return &TenantService{
		tenantRepo: tenantRepo,
		apiKeyRepo: apiKeyRepo,
		logger:     logger,
	}
}

// CreateTenant creates a new tenant and generates an API key.
// Returns the tenant and the raw API key (shown once).
func (s *TenantService) CreateTenant(ctx context.Context, name, email string) (*models.Tenant, string, error) {
	tenant := &models.Tenant{
		Name:      name,
		Email:     email,
		Status:    models.TenantStatusActive,
		RateLimit: 100,
	}

	if err := s.tenantRepo.Create(ctx, tenant); err != nil {
		return nil, "", fmt.Errorf("create tenant: %w", err)
	}

	rawKey, err := s.CreateAPIKey(ctx, tenant.ID, "default")
	if err != nil {
		return nil, "", fmt.Errorf("create api key: %w", err)
	}

	s.logger.Info("tenant created", "tenant_id", tenant.ID, "email", email)
	return tenant, rawKey, nil
}

// CreateAPIKey generates a new API key for a tenant.
// Returns the raw key (shown once, never stored).
func (s *TenantService) CreateAPIKey(ctx context.Context, tenantID uuid.UUID, label string) (string, error) {
	rawKey, err := generateAPIKey()
	if err != nil {
		return "", fmt.Errorf("generate api key: %w", err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(rawKey), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash api key: %w", err)
	}

	prefix := rawKey[:12] // "rl_live_" + 4 chars

	apiKey := &models.APIKey{
		TenantID: tenantID,
		KeyHash:  string(hash),
		KeyPrefix: prefix,
		Label:    label,
	}

	if err := s.apiKeyRepo.Create(ctx, apiKey); err != nil {
		return "", fmt.Errorf("store api key: %w", err)
	}

	return rawKey, nil
}

func (s *TenantService) GetTenant(ctx context.Context, id uuid.UUID) (*models.Tenant, error) {
	return s.tenantRepo.GetByID(ctx, id)
}

// generateAPIKey generates a random API key in the format rl_live_<32 hex chars>.
func generateAPIKey() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "rl_live_" + hex.EncodeToString(b), nil
}
