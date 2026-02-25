package models

import (
	"time"

	"github.com/google/uuid"
)

type ChainType string

const (
	ChainTypeEVM    ChainType = "evm"
	ChainTypeSolana ChainType = "solana"
)

type Chain struct {
	ID               uuid.UUID `json:"id"`
	ChainID          int64     `json:"chain_id"`
	Name             string    `json:"name"`
	DisplayName      string    `json:"display_name"`
	RPCURL           string    `json:"rpc_url"`
	ChainType        ChainType `json:"chain_type"`
	NativeCurrency   string    `json:"native_currency"`
	BlockTimeMs      int       `json:"block_time_ms"`
	IsTestnet        bool      `json:"is_testnet"`
	IsActive         bool      `json:"is_active"`
	ExplorerURL      *string   `json:"explorer_url,omitempty"`
	ForwarderAddress *string   `json:"forwarder_address,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}
