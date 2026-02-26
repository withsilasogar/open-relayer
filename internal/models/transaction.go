package models

import (
	"math/big"
	"time"

	"github.com/google/uuid"
)

type TxStatus string

const (
	TxStatusQueued    TxStatus = "queued"
	TxStatusPending   TxStatus = "pending"
	TxStatusConfirmed TxStatus = "confirmed"
	TxStatusFailed    TxStatus = "failed"
	TxStatusDropped   TxStatus = "dropped"
	TxStatusReplaced  TxStatus = "replaced"
)

type Transaction struct {
	ID               uuid.UUID  `json:"id"`
	TenantID         uuid.UUID  `json:"tenant_id"`
	ChainID          uuid.UUID  `json:"chain_id"`
	WalletID         *uuid.UUID `json:"wallet_id,omitempty"`
	IdempotencyKey   *string    `json:"idempotency_key,omitempty"`
	TargetAddress    string     `json:"target_address"`
	CallData         []byte     `json:"call_data"`
	SenderAddress    string     `json:"sender_address"`
	TxHash           *string    `json:"tx_hash,omitempty"`
	Nonce            *int64     `json:"nonce,omitempty"`
	GasPrice         *big.Int   `json:"gas_price,omitempty"`
	GasLimit         *int64     `json:"gas_limit,omitempty"`
	GasUsed          *int64     `json:"gas_used,omitempty"`
	GasCostWei       *big.Int   `json:"gas_cost_wei,omitempty"`
	BlockNumber      *int64     `json:"block_number,omitempty"`
	Status           TxStatus   `json:"status"`
	Attempts         int        `json:"attempts"`
	MaxAttempts      int        `json:"max_attempts"`
	ErrorMessage     *string    `json:"error_message,omitempty"`
	SolanaSignature  *string    `json:"solana_signature,omitempty"`
	MetaTxSignature  []byte     `json:"-"`
	ForwarderNonce   *int64     `json:"forwarder_nonce,omitempty"`
	QueuedAt         time.Time  `json:"queued_at"`
	SubmittedAt      *time.Time `json:"submitted_at,omitempty"`
	ConfirmedAt      *time.Time `json:"confirmed_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type TransactionFilter struct {
	TenantID *uuid.UUID
	ChainID  *uuid.UUID
	Status   *TxStatus
	Limit    int
	Cursor   *uuid.UUID
}
