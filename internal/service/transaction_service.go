package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/repository"
)

type TransactionService struct {
	txRepo *repository.TransactionRepository
}

func NewTransactionService(txRepo *repository.TransactionRepository) *TransactionService {
	return &TransactionService{txRepo: txRepo}
}

func (s *TransactionService) GetTransaction(ctx context.Context, tenantID, txID uuid.UUID) (*models.Transaction, error) {
	tx, err := s.txRepo.GetByID(ctx, txID)
	if err != nil {
		return nil, fmt.Errorf("transaction not found: %w", err)
	}

	if tx.TenantID != tenantID {
		return nil, fmt.Errorf("transaction not found")
	}

	return tx, nil
}

func (s *TransactionService) ListTransactions(ctx context.Context, tenantID uuid.UUID, filter models.TransactionFilter) ([]models.Transaction, error) {
	filter.TenantID = &tenantID
	return s.txRepo.List(ctx, filter)
}
