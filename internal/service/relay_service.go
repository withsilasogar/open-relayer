package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"

	"github.com/rev/relayer/internal/chain/evm"
	"github.com/rev/relayer/internal/config"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/queue"
	"github.com/rev/relayer/internal/repository"
)

type RelayService struct {
	txRepo     *repository.TransactionRepository
	chainRepo  *repository.ChainRepository
	walletRepo *repository.WalletRepository
	queue      *queue.Queue
	security   config.SecurityConfig
	logger     *slog.Logger
}

func NewRelayService(
	txRepo *repository.TransactionRepository,
	chainRepo *repository.ChainRepository,
	walletRepo *repository.WalletRepository,
	q *queue.Queue,
	security config.SecurityConfig,
	logger *slog.Logger,
) *RelayService {
	return &RelayService{
		txRepo:     txRepo,
		chainRepo:  chainRepo,
		walletRepo: walletRepo,
		queue:      q,
		security:   security,
		logger:     logger,
	}
}

type RelayRequest struct {
	ChainID       int64  `json:"chain_id"`
	TargetAddress string `json:"target"`
	CallData      string `json:"data"`      // hex-encoded function calldata
	SenderAddress string `json:"sender"`    // original signer address
	Signature     string `json:"signature"` // EIP-712 signature (EVM) or base58 sig (Solana)
	Gas           int64  `json:"gas"`       // gas limit the user agreed to (part of ForwardRequest)
	Nonce         int64  `json:"nonce"`     // sender's forwarder nonce (part of ForwardRequest)
}

type RelayResponse struct {
	ID     uuid.UUID `json:"id"`
	Status string    `json:"status"`
	Chain  string    `json:"chain"`
}

// SubmitRelay validates and queues a relay transaction.
func (s *RelayService) SubmitRelay(ctx context.Context, tenantID uuid.UUID, req RelayRequest) (*RelayResponse, error) {
	// --- Security: check blocked senders ---
	senderLower := strings.ToLower(req.SenderAddress)
	if s.security.BlockedSenders[senderLower] {
		return nil, fmt.Errorf("sender address is blocked")
	}

	// --- Security: enforce gas ceiling ---
	if req.Gas > 0 && uint64(req.Gas) > s.security.MaxGasLimit {
		return nil, fmt.Errorf("gas limit %d exceeds maximum allowed %d", req.Gas, s.security.MaxGasLimit)
	}

	// Validate chain
	chain, err := s.chainRepo.GetByChainID(ctx, req.ChainID)
	if err != nil {
		return nil, fmt.Errorf("invalid chain_id %d: %w", req.ChainID, err)
	}
	if !chain.IsActive {
		return nil, fmt.Errorf("chain %s is not active", chain.Name)
	}

	// Validate that we have a wallet for this chain
	_, err = s.walletRepo.GetActiveByChain(ctx, chain.ID)
	if err != nil {
		return nil, fmt.Errorf("no active wallet for chain %s: %w", chain.Name, err)
	}

	// Decode calldata
	callData, err := hexDecode(req.CallData)
	if err != nil {
		return nil, fmt.Errorf("invalid call data: %w", err)
	}

	// --- Security: enforce calldata size limit ---
	if len(callData) > s.security.MaxCalldataBytes {
		return nil, fmt.Errorf("calldata size %d bytes exceeds maximum allowed %d bytes", len(callData), s.security.MaxCalldataBytes)
	}

	// Decode signature
	sigBytes, err := hexDecode(req.Signature)
	if err != nil {
		return nil, fmt.Errorf("invalid signature: %w", err)
	}

	// Chain-type-specific validation
	if chain.ChainType == models.ChainTypeEVM {
		if err := s.validateEVMRelay(chain, req, callData, sigBytes); err != nil {
			return nil, fmt.Errorf("EVM validation failed: %w", err)
		}
	}

	// Store forwarder nonce
	var fwdNonce *int64
	if chain.ChainType == models.ChainTypeEVM && req.Nonce >= 0 {
		n := req.Nonce
		fwdNonce = &n
	}

	// Create transaction record
	tx := &models.Transaction{
		TenantID:        tenantID,
		ChainID:         chain.ID,
		TargetAddress:   req.TargetAddress,
		CallData:        callData,
		SenderAddress:   req.SenderAddress,
		Status:          models.TxStatusQueued,
		MetaTxSignature: sigBytes,
		ForwarderNonce:  fwdNonce,
	}

	if err := s.txRepo.Create(ctx, tx); err != nil {
		return nil, fmt.Errorf("create transaction: %w", err)
	}

	// Enqueue for processing
	payload, err := json.Marshal(map[string]string{
		"transaction_id": tx.ID.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal queue payload: %w", err)
	}

	queueName := queue.QueueName(chain.Name)
	if err := s.queue.Enqueue(ctx, queueName, payload); err != nil {
		return nil, fmt.Errorf("enqueue transaction: %w", err)
	}

	s.logger.Info("relay queued",
		"tx_id", tx.ID,
		"tenant_id", tenantID,
		"chain", chain.Name,
		"target", req.TargetAddress,
		"sender", req.SenderAddress,
	)

	return &RelayResponse{
		ID:     tx.ID,
		Status: string(models.TxStatusQueued),
		Chain:  chain.Name,
	}, nil
}

// validateEVMRelay performs EVM-specific validation:
//  1. Ensures the chain has a forwarder contract configured
//  2. Recovers the signer from the EIP-712 signature
//  3. Verifies the recovered address matches the declared sender
func (s *RelayService) validateEVMRelay(
	chain *models.Chain,
	req RelayRequest,
	callData []byte,
	signature []byte,
) error {
	// Forwarder must be configured for EVM chains
	if chain.ForwarderAddress == nil || *chain.ForwarderAddress == "" {
		return fmt.Errorf("chain %s has no trusted forwarder configured", chain.DisplayName)
	}

	if len(signature) != 65 {
		return fmt.Errorf("EIP-712 signature must be 65 bytes, got %d", len(signature))
	}

	if !common.IsHexAddress(req.SenderAddress) {
		return fmt.Errorf("invalid sender address: %s", req.SenderAddress)
	}
	if !common.IsHexAddress(req.TargetAddress) {
		return fmt.Errorf("invalid target address: %s", req.TargetAddress)
	}

	// Build the ForwardRequest that the user signed
	forwarderAddr := common.HexToAddress(*chain.ForwarderAddress)
	domain := evm.DefaultForwarderDomain(big.NewInt(chain.ChainID), forwarderAddr)

	fwdReq := evm.ForwardRequest{
		From:  common.HexToAddress(req.SenderAddress),
		To:    common.HexToAddress(req.TargetAddress),
		Value: big.NewInt(0),
		Gas:   big.NewInt(req.Gas),
		Nonce: big.NewInt(req.Nonce),
		Data:  callData,
	}

	// Verify: recover signer and assert it matches the declared sender
	if err := evm.ValidateForwardRequestSignature(domain, fwdReq, signature); err != nil {
		return fmt.Errorf("signature verification: %w", err)
	}

	return nil
}

// hexDecode decodes a hex string (with or without 0x prefix) to bytes.
func hexDecode(data string) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty hex string")
	}
	data = strings.TrimPrefix(data, "0x")
	b, err := hex.DecodeString(data)
	if err != nil {
		return nil, fmt.Errorf("hex decode: %w", err)
	}
	return b, nil
}
