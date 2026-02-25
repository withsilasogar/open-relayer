package models

import (
	"math/big"
	"time"

	"github.com/google/uuid"
)

type Wallet struct {
	ID               uuid.UUID  `json:"id"`
	ChainID          uuid.UUID  `json:"chain_id"`
	Address          string     `json:"address"`
	EncryptedKey     []byte     `json:"-"`
	KeyNonce         []byte     `json:"-"`
	Nonce            int64      `json:"nonce"`
	BalanceWei       *big.Int   `json:"balance_wei"`
	IsActive         bool       `json:"is_active"`
	LastBalanceCheck *time.Time `json:"last_balance_check,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}
