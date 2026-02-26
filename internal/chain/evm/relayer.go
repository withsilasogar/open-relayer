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
	client               *Client
	nonceManager         *NonceManager
	logger               *slog.Logger
	simulateBeforeSubmit bool
	maxGasLimit          uint64
	speedUpMaxMultiplier int64
}

// RelayerConfig holds security-related settings for the relayer.
type RelayerConfig struct {
	SimulateBeforeSubmit bool
	MaxGasLimit          uint64
	SpeedUpMaxMultiplier int64
}

func NewRelayer(ctx context.Context, rpcURL string, rdb *redis.Client, logger *slog.Logger) (*Relayer, error) {
	return NewRelayerWithConfig(ctx, rpcURL, rdb, logger, RelayerConfig{
		SimulateBeforeSubmit: true,
		MaxGasLimit:          10_000_000,
		SpeedUpMaxMultiplier: 3,
	})
}

func NewRelayerWithConfig(ctx context.Context, rpcURL string, rdb *redis.Client, logger *slog.Logger, cfg RelayerConfig) (*Relayer, error) {
	client, err := NewClient(ctx, rpcURL, logger)
	if err != nil {
		return nil, err
	}

	nm := NewNonceManager(client, rdb, logger)

	return &Relayer{
		client:               client,
		nonceManager:         nm,
		logger:               logger,
		simulateBeforeSubmit: cfg.SimulateBeforeSubmit,
		maxGasLimit:          cfg.MaxGasLimit,
		speedUpMaxMultiplier: cfg.SpeedUpMaxMultiplier,
	}, nil
}

func (r *Relayer) ChainType() string {
	return "evm"
}

// NonceManager returns the underlying nonce manager, useful for nonce reset operations.
func (r *Relayer) NonceManager() *NonceManager {
	return r.nonceManager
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

	// Determine the call target and data
	to := parseAddress(req.TargetAddress)
	callData := req.CallData
	var fwdReq *ForwardRequest
	if req.ForwarderAddress != "" && len(req.Signature) > 0 {
		to = parseAddress(req.ForwarderAddress)
		fr := ForwardRequest{
			From:  parseAddress(req.SenderAddress),
			To:    parseAddress(req.TargetAddress),
			Value: big.NewInt(0),
			Gas:   big.NewInt(int64(req.GasLimit)),
			Nonce: big.NewInt(int64(req.ForwarderNonce)),
			Data:  req.CallData,
		}
		fwdReq = &fr
		encoded, err := EncodeForwarderExecute(fr, req.Signature)
		if err != nil {
			return nil, fmt.Errorf("encode forwarder execute: %w", err)
		}
		callData = encoded
	}

	// --- Security: simulate forwarder.verify() before spending a nonce ---
	if r.simulateBeforeSubmit && fwdReq != nil {
		if err := r.simulateVerify(ctx, walletAddress, to, *fwdReq, req.Signature); err != nil {
			return nil, fmt.Errorf("pre-submission simulation failed: %w", err)
		}
	}

	// Acquire nonce (after simulation passes, so we don't waste nonces)
	nonce, err := r.nonceManager.AcquireNonce(ctx, walletAddress.Hex())
	if err != nil {
		return nil, fmt.Errorf("acquire nonce: %w", err)
	}

	// Estimate gas if not provided
	gasLimit := req.GasLimit
	if gasLimit == 0 {
		gasLimit, err = r.client.EstimateGas(ctx, walletAddress, to, callData)
		if err != nil {
			return nil, fmt.Errorf("estimate gas: %w", err)
		}
	}

	// --- Security: enforce gas ceiling ---
	if r.maxGasLimit > 0 && gasLimit > r.maxGasLimit {
		return nil, fmt.Errorf("estimated gas %d exceeds maximum allowed %d", gasLimit, r.maxGasLimit)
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

// simulateVerify calls forwarder.verify(req, sig) via eth_call to check
// whether the meta-transaction will be accepted by the on-chain forwarder
// before we spend gas broadcasting it.
func (r *Relayer) simulateVerify(ctx context.Context, from, forwarder common.Address, req ForwardRequest, signature []byte) error {
	verifyData, err := EncodeForwarderVerify(req, signature)
	if err != nil {
		return fmt.Errorf("encode verify call: %w", err)
	}

	result, err := r.client.CallContract(ctx, from, forwarder, verifyData)
	if err != nil {
		return fmt.Errorf("forwarder.verify() reverted: %w", err)
	}

	// verify() returns a single bool. The ABI-encoded true is 32 bytes with
	// the last byte == 1. If it returns false, the forwarder will reject.
	if len(result) < 32 {
		return fmt.Errorf("unexpected verify result length: %d", len(result))
	}
	if result[31] != 1 {
		return fmt.Errorf("forwarder.verify() returned false: signature or nonce invalid on-chain")
	}

	r.logger.Debug("forwarder.verify() simulation passed",
		"from", req.From.Hex(),
		"to", req.To.Hex(),
		"nonce", req.Nonce.String(),
	)
	return nil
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
// originalGasPrice is the gas price of the very first submission (not the last bump).
// This is used to enforce the cumulative speed-up ceiling.
func (r *Relayer) SubmitSpeedUp(ctx context.Context, walletKey []byte, nonce uint64, target common.Address, callData []byte, oldGasPrice *big.Int, originalGasPrice *big.Int, gasLimit uint64) (*chain.SubmitResult, error) {
	privateKey, err := ethcrypto.ToECDSA(walletKey)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}

	// Bump gas price by 20%
	newGasPrice := new(big.Int).Mul(oldGasPrice, big.NewInt(120))
	newGasPrice.Div(newGasPrice, big.NewInt(100))

	// --- Security: cap cumulative gas price escalation ---
	// Prevent unbounded gas spend by capping at multiplier * original price.
	if r.speedUpMaxMultiplier > 0 && originalGasPrice != nil && originalGasPrice.Sign() > 0 {
		ceiling := new(big.Int).Mul(originalGasPrice, big.NewInt(r.speedUpMaxMultiplier))
		if newGasPrice.Cmp(ceiling) > 0 {
			r.logger.Warn("speed-up gas price capped at ceiling",
				"requested", newGasPrice.String(),
				"ceiling", ceiling.String(),
				"multiplier", r.speedUpMaxMultiplier,
			)
			newGasPrice = ceiling
		}
	}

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
