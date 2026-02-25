package evm

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"log/slog"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/redis/go-redis/v9"
	"github.com/rev/relayer/internal/chain"
)

type Relayer struct {
	client       *Client
	nonceManager *NonceManager
	logger       *slog.Logger
}

func NewRelayer(ctx context.Context, rpcURL string, rdb *redis.Client, logger *slog.Logger) (*Relayer, error) {
	client, err := NewClient(ctx, rpcURL, logger)
	if err != nil {
		return nil, err
	}

	nm := NewNonceManager(client, rdb, logger)

	return &Relayer{
		client:       client,
		nonceManager: nm,
		logger:       logger,
	}, nil
}

func (r *Relayer) ChainType() string {
	return "evm"
}

func (r *Relayer) Close() {
	r.client.Close()
}

func (r *Relayer) GetBalance(ctx context.Context, address string) (*big.Int, error) {
	return r.client.GetBalance(ctx, address)
}

func (r *Relayer) EstimateGas(ctx context.Context, req chain.SubmitRequest) (uint64, error) {
	from := parseAddress(req.WalletAddress)
	to := parseAddress(req.TargetAddress)

	callTo := to
	callData := req.CallData

	// If there's a forwarder, encode the execute() call against the forwarder
	if req.ForwarderAddress != "" && len(req.Signature) > 0 {
		callTo = parseAddress(req.ForwarderAddress)
		fwdReq := ForwardRequest{
			From:  parseAddress(req.SenderAddress),
			To:    parseAddress(req.TargetAddress),
			Value: big.NewInt(0),
			Gas:   big.NewInt(int64(req.GasLimit)),
			Nonce: big.NewInt(int64(req.ForwarderNonce)),
			Data:  req.CallData,
		}
		encoded, err := EncodeForwarderExecute(fwdReq, req.Signature)
		if err != nil {
			return 0, fmt.Errorf("encode forwarder call for gas estimate: %w", err)
		}
		callData = encoded
	}

	return r.client.EstimateGas(ctx, from, callTo, callData)
}

func (r *Relayer) SubmitTransaction(ctx context.Context, req chain.SubmitRequest) (*chain.SubmitResult, error) {
	privateKey, err := ethcrypto.ToECDSA(req.WalletKey)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}

	walletAddress := ethcrypto.PubkeyToAddress(privateKey.PublicKey)

	// Acquire nonce
	nonce, err := r.nonceManager.AcquireNonce(ctx, walletAddress.Hex())
	if err != nil {
		return nil, fmt.Errorf("acquire nonce: %w", err)
	}

	// Determine the call target and data
	to := parseAddress(req.TargetAddress)
	callData := req.CallData
	if req.ForwarderAddress != "" && len(req.Signature) > 0 {
		to = parseAddress(req.ForwarderAddress)
		fwdReq := ForwardRequest{
			From:  parseAddress(req.SenderAddress),
			To:    parseAddress(req.TargetAddress),
			Value: big.NewInt(0),
			Gas:   big.NewInt(int64(req.GasLimit)),
			Nonce: big.NewInt(int64(req.ForwarderNonce)),
			Data:  req.CallData,
		}
		encoded, err := EncodeForwarderExecute(fwdReq, req.Signature)
		if err != nil {
			return nil, fmt.Errorf("encode forwarder execute: %w", err)
		}
		callData = encoded
	}

	// Estimate gas if not provided
	gasLimit := req.GasLimit
	if gasLimit == 0 {
		gasLimit, err = r.client.EstimateGas(ctx, walletAddress, to, callData)
		if err != nil {
			return nil, fmt.Errorf("estimate gas: %w", err)
		}
	}

	// Get gas price
	gasPrice, err := r.client.SuggestGasPrice(ctx)
	if err != nil {
		return nil, fmt.Errorf("suggest gas price: %w", err)
	}

	// Build and sign the transaction
	tx := types.NewTx(&types.LegacyTx{
		Nonce:    nonce,
		To:       &to,
		Value:    big.NewInt(0),
		Gas:      gasLimit,
		GasPrice: gasPrice,
		Data:     callData,
	})

	signedTx, err := types.SignTx(tx, types.NewEIP155Signer(r.client.chainID), privateKey)
	if err != nil {
		return nil, fmt.Errorf("sign transaction: %w", err)
	}

	// Submit
	if err := r.client.eth.SendTransaction(ctx, signedTx); err != nil {
		// On nonce error, reset and retry once
		r.logger.Error("send transaction failed", "error", err, "nonce", nonce)
		return nil, fmt.Errorf("send transaction: %w", err)
	}

	r.logger.Info("transaction submitted",
		"tx_hash", signedTx.Hash().Hex(),
		"nonce", nonce,
		"gas_limit", gasLimit,
		"gas_price", gasPrice.String(),
	)

	return &chain.SubmitResult{
		TxHash:   signedTx.Hash().Hex(),
		Nonce:    nonce,
		GasPrice: gasPrice,
		GasLimit: gasLimit,
	}, nil
}

func (r *Relayer) GetTransactionStatus(ctx context.Context, txHash string) (*chain.TxStatusResult, error) {
	hash := common.HexToHash(txHash)

	receipt, err := r.client.eth.TransactionReceipt(ctx, hash)
	if err != nil {
		// Transaction not yet mined
		_, pending, err2 := r.client.eth.TransactionByHash(ctx, hash)
		if err2 != nil {
			return &chain.TxStatusResult{Status: chain.TxStatusNotFound}, nil
		}
		if pending {
			return &chain.TxStatusResult{Status: chain.TxStatusPending}, nil
		}
		return &chain.TxStatusResult{Status: chain.TxStatusNotFound}, nil
	}

	gasCost := new(big.Int).Mul(
		new(big.Int).SetUint64(receipt.GasUsed),
		receipt.EffectiveGasPrice,
	)

	if receipt.Status == types.ReceiptStatusSuccessful {
		return &chain.TxStatusResult{
			Status:      chain.TxStatusConfirmed,
			BlockNumber: receipt.BlockNumber.Int64(),
			GasUsed:     int64(receipt.GasUsed),
			GasCost:     gasCost,
		}, nil
	}

	return &chain.TxStatusResult{
		Status:      chain.TxStatusFailed,
		BlockNumber: receipt.BlockNumber.Int64(),
		GasUsed:     int64(receipt.GasUsed),
		GasCost:     gasCost,
	}, nil
}

// parseAddress converts a hex string to an Ethereum address.
func parseAddress(addr string) common.Address {
	return common.HexToAddress(addr)
}

// SubmitSpeedUp resubmits a transaction with a higher gas price (same nonce).
func (r *Relayer) SubmitSpeedUp(ctx context.Context, walletKey []byte, nonce uint64, target common.Address, callData []byte, oldGasPrice *big.Int, gasLimit uint64) (*chain.SubmitResult, error) {
	privateKey, err := ethcrypto.ToECDSA(walletKey)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}

	// Bump gas price by 20%
	newGasPrice := new(big.Int).Mul(oldGasPrice, big.NewInt(120))
	newGasPrice.Div(newGasPrice, big.NewInt(100))

	tx := types.NewTx(&types.LegacyTx{
		Nonce:    nonce,
		To:       &target,
		Value:    big.NewInt(0),
		Gas:      gasLimit,
		GasPrice: newGasPrice,
		Data:     callData,
	})

	signedTx, err := types.SignTx(tx, types.NewEIP155Signer(r.client.chainID), privateKey)
	if err != nil {
		return nil, fmt.Errorf("sign speed-up tx: %w", err)
	}

	if err := r.client.eth.SendTransaction(ctx, signedTx); err != nil {
		return nil, fmt.Errorf("send speed-up tx: %w", err)
	}

	return &chain.SubmitResult{
		TxHash:   signedTx.Hash().Hex(),
		Nonce:    nonce,
		GasPrice: newGasPrice,
		GasLimit: gasLimit,
	}, nil
}

// DeriveAddress derives the Ethereum address from a private key.
func DeriveAddress(privateKey *ecdsa.PrivateKey) common.Address {
	return ethcrypto.PubkeyToAddress(privateKey.PublicKey)
}

// GenerateKey generates a new ECDSA private key for use as a wallet.
func GenerateKey() (*ecdsa.PrivateKey, error) {
	return ethcrypto.GenerateKey()
}
