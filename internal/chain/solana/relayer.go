package solana

import (
	"context"
	"fmt"
	"log/slog"
	"math/big"

	"github.com/rev/relayer/internal/chain"
)

// Relayer implements chain.ChainClient for Solana.
type Relayer struct {
	client *Client
	logger *slog.Logger
}

func NewRelayer(rpcURL string, logger *slog.Logger) *Relayer {
	return &Relayer{
		client: NewClient(rpcURL, logger),
		logger: logger,
	}
}

func (r *Relayer) ChainType() string {
	return "solana"
}

func (r *Relayer) Close() {
	r.client.Close()
}

func (r *Relayer) GetBalance(ctx context.Context, address string) (*big.Int, error) {
	return r.client.GetBalance(ctx, address)
}

func (r *Relayer) EstimateGas(ctx context.Context, req chain.SubmitRequest) (uint64, error) {
	// Solana uses a fixed fee structure (5000 lamports per signature).
	// For compute budget, return a default estimate.
	return 200000, nil
}

// SubmitTransaction submits a transaction to Solana with the platform wallet as fee payer.
// The caller is expected to have already built and partially signed the transaction.
// The CallData field should contain the base64-encoded serialized transaction.
func (r *Relayer) SubmitTransaction(ctx context.Context, req chain.SubmitRequest) (*chain.SubmitResult, error) {
	// The CallData should be a base64-encoded transaction with the fee payer signature.
	// In a full implementation, we would:
	// 1. Deserialize the transaction
	// 2. Set the fee payer to our wallet
	// 3. Sign with our wallet key
	// 4. Serialize and send
	//
	// For now, we send the pre-built transaction directly.
	txBase64 := string(req.CallData)

	signature, err := r.client.SendRawTransaction(ctx, txBase64)
	if err != nil {
		return nil, fmt.Errorf("submit solana transaction: %w", err)
	}

	r.logger.Info("solana transaction submitted", "signature", signature)

	return &chain.SubmitResult{
		SolanaSignature: signature,
	}, nil
}

func (r *Relayer) GetTransactionStatus(ctx context.Context, txHash string) (*chain.TxStatusResult, error) {
	statuses, err := r.client.GetSignatureStatuses(ctx, []string{txHash})
	if err != nil {
		return nil, fmt.Errorf("get signature status: %w", err)
	}

	if len(statuses) == 0 || statuses[0].ConfirmationStatus == nil {
		return &chain.TxStatusResult{Status: chain.TxStatusNotFound}, nil
	}

	status := statuses[0]

	if status.Err != nil {
		return &chain.TxStatusResult{
			Status:      chain.TxStatusFailed,
			BlockNumber: int64(status.Slot),
		}, nil
	}

	switch *status.ConfirmationStatus {
	case "finalized", "confirmed":
		return &chain.TxStatusResult{
			Status:      chain.TxStatusConfirmed,
			BlockNumber: int64(status.Slot),
			GasUsed:     5000, // Standard Solana fee in lamports
			GasCost:     big.NewInt(5000),
		}, nil
	default:
		return &chain.TxStatusResult{Status: chain.TxStatusPending}, nil
	}
}

