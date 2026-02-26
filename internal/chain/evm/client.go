package evm

import (
	"context"
	"fmt"
	"log/slog"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

type Client struct {
	eth     *ethclient.Client
	chainID *big.Int
	rpcURL  string
	logger  *slog.Logger
}

func NewClient(ctx context.Context, rpcURL string, logger *slog.Logger) (*Client, error) {
	eth, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return nil, fmt.Errorf("dial evm rpc: %w", err)
	}

	chainID, err := eth.ChainID(ctx)
	if err != nil {
		eth.Close()
		return nil, fmt.Errorf("get chain id: %w", err)
	}

	logger.Info("connected to EVM chain", "chain_id", chainID.Int64(), "rpc_url", rpcURL)

	return &Client{
		eth:     eth,
		chainID: chainID,
		rpcURL:  rpcURL,
		logger:  logger,
	}, nil
}

func (c *Client) EthClient() *ethclient.Client {
	return c.eth
}

func (c *Client) ChainID() *big.Int {
	return c.chainID
}

func (c *Client) Close() {
	c.eth.Close()
}

func (c *Client) GetBalance(ctx context.Context, address string) (*big.Int, error) {
	addr := parseAddress(address)
	balance, err := c.eth.BalanceAt(ctx, addr, nil)
	if err != nil {
		return nil, fmt.Errorf("get balance: %w", err)
	}
	return balance, nil
}

// CallContract executes a read-only eth_call against the given contract.
// Used for dry-run simulation (e.g. forwarder.verify()) before broadcast.
func (c *Client) CallContract(ctx context.Context, from, to common.Address, data []byte) ([]byte, error) {
	msg := ethereum.CallMsg{
		From: from,
		To:   &to,
		Data: data,
	}
	result, err := c.eth.CallContract(ctx, msg, nil)
	if err != nil {
		return nil, fmt.Errorf("call contract: %w", err)
	}
	return result, nil
}
