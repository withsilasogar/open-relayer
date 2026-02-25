package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"

	"github.com/rev/relayer/internal/crypto"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/repository"
)

type WalletService struct {
	walletRepo *repository.WalletRepository
	chainRepo  *repository.ChainRepository
	encKey     []byte
	logger     *slog.Logger
}

func NewWalletService(
	walletRepo *repository.WalletRepository,
	chainRepo *repository.ChainRepository,
	encryptionKey []byte,
	logger *slog.Logger,
) *WalletService {
	return &WalletService{
		walletRepo: walletRepo,
		chainRepo:  chainRepo,
		encKey:     encryptionKey,
		logger:     logger,
	}
}

// CreateEVMWallet generates a new EVM wallet for the given chain and stores it encrypted.
func (s *WalletService) CreateEVMWallet(ctx context.Context, chainID uuid.UUID) (*models.Wallet, error) {
	// Verify chain exists and is EVM
	chain, err := s.chainRepo.GetByID(ctx, chainID)
	if err != nil {
		return nil, fmt.Errorf("get chain: %w", err)
	}
	if chain.ChainType != models.ChainTypeEVM {
		return nil, fmt.Errorf("chain %s is not EVM", chain.Name)
	}

	// Generate key
	privateKey, err := ethcrypto.GenerateKey()
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}

	address := ethcrypto.PubkeyToAddress(privateKey.PublicKey).Hex()
	keyBytes := ethcrypto.FromECDSA(privateKey)

	// Encrypt
	encryptedKey, nonce, err := crypto.Encrypt(keyBytes, s.encKey)
	if err != nil {
		return nil, fmt.Errorf("encrypt key: %w", err)
	}

	wallet := &models.Wallet{
		ChainID:      chainID,
		Address:      address,
		EncryptedKey: encryptedKey,
		KeyNonce:     nonce,
		IsActive:     true,
	}

	if err := s.walletRepo.Create(ctx, wallet); err != nil {
		return nil, fmt.Errorf("store wallet: %w", err)
	}

	s.logger.Info("wallet created", "chain", chain.Name, "address", address)
	return wallet, nil
}

// DecryptWalletKey decrypts the private key for a wallet.
func (s *WalletService) DecryptWalletKey(wallet *models.Wallet) ([]byte, error) {
	key, err := crypto.Decrypt(wallet.EncryptedKey, wallet.KeyNonce, s.encKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt wallet key: %w", err)
	}
	return key, nil
}

func (s *WalletService) GetActiveWalletForChain(ctx context.Context, chainID uuid.UUID) (*models.Wallet, error) {
	return s.walletRepo.GetActiveByChain(ctx, chainID)
}

func (s *WalletService) ListWallets(ctx context.Context) ([]models.Wallet, error) {
	return s.walletRepo.ListAll(ctx)
}
