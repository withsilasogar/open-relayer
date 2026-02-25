package chain

import (
	"context"
	"math/big"
)

// ChainClient is the interface that all blockchain clients must implement.
type ChainClient interface {
	SubmitTransaction(ctx context.Context, req SubmitRequest) (*SubmitResult, error)
	GetTransactionStatus(ctx context.Context, txHash string) (*TxStatusResult, error)
	GetBalance(ctx context.Context, address string) (*big.Int, error)
	EstimateGas(ctx context.Context, req SubmitRequest) (uint64, error)
	ChainType() string
	Close()
}

type SubmitRequest struct {
	TargetAddress    string
	CallData         []byte
	SenderAddress    string
	WalletAddress    string
	WalletKey        []byte // decrypted private key
	Nonce            uint64
	GasLimit         uint64
	ForwarderAddress string // ERC-2771 trusted forwarder (EVM only)
	Signature        []byte // EIP-712 meta-tx signature from the original sender
	ForwarderNonce   uint64 // sender's nonce on the forwarder contract
}

type SubmitResult struct {
	TxHash          string
	SolanaSignature string
	Nonce           uint64
	GasPrice        *big.Int
	GasLimit        uint64
}

type TxStatus string

const (
	TxStatusPending   TxStatus = "pending"
	TxStatusConfirmed TxStatus = "confirmed"
	TxStatusFailed    TxStatus = "failed"
	TxStatusNotFound  TxStatus = "not_found"
)

type TxStatusResult struct {
	Status      TxStatus
	BlockNumber int64
	GasUsed     int64
	GasCost     *big.Int
}
