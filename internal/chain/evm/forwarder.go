package evm

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// MinimalForwarder ABI — matches OpenZeppelin's MinimalForwarder.sol
// Only the `execute` function is needed for encoding relay calls.
const minimalForwarderABI = `[
	{
		"inputs": [
			{
				"components": [
					{"internalType": "address", "name": "from", "type": "address"},
					{"internalType": "address", "name": "to", "type": "address"},
					{"internalType": "uint256", "name": "value", "type": "uint256"},
					{"internalType": "uint256", "name": "gas", "type": "uint256"},
					{"internalType": "uint256", "name": "nonce", "type": "uint256"},
					{"internalType": "bytes",   "name": "data", "type": "bytes"}
				],
				"internalType": "struct MinimalForwarder.ForwardRequest",
				"name": "req",
				"type": "tuple"
			},
			{
				"internalType": "bytes",
				"name": "signature",
				"type": "bytes"
			}
		],
		"name": "execute",
		"outputs": [
			{"internalType": "bool",  "name": "", "type": "bool"},
			{"internalType": "bytes", "name": "", "type": "bytes"}
		],
		"stateMutability": "payable",
		"type": "function"
	},
	{
		"inputs": [
			{
				"components": [
					{"internalType": "address", "name": "from", "type": "address"},
					{"internalType": "address", "name": "to", "type": "address"},
					{"internalType": "uint256", "name": "value", "type": "uint256"},
					{"internalType": "uint256", "name": "gas", "type": "uint256"},
					{"internalType": "uint256", "name": "nonce", "type": "uint256"},
					{"internalType": "bytes",   "name": "data", "type": "bytes"}
				],
				"internalType": "struct MinimalForwarder.ForwardRequest",
				"name": "req",
				"type": "tuple"
			},
			{
				"internalType": "bytes",
				"name": "signature",
				"type": "bytes"
			}
		],
		"name": "verify",
		"outputs": [
			{"internalType": "bool", "name": "", "type": "bool"}
		],
		"stateMutability": "view",
		"type": "function"
	},
	{
		"inputs": [
			{"internalType": "address", "name": "owner", "type": "address"}
		],
		"name": "getNonce",
		"outputs": [
			{"internalType": "uint256", "name": "", "type": "uint256"}
		],
		"stateMutability": "view",
		"type": "function"
	}
]`

// forwarderABI is the parsed ABI — initialized once.
var forwarderABI abi.ABI

func init() {
	var err error
	forwarderABI, err = abi.JSON(strings.NewReader(minimalForwarderABI))
	if err != nil {
		panic(fmt.Sprintf("failed to parse MinimalForwarder ABI: %v", err))
	}
}

// abiForwardRequest is the struct layout that matches the Solidity tuple.
// go-ethereum's abi.Pack requires an exported struct with `abi:""` tags.
type abiForwardRequest struct {
	From  common.Address `abi:"from"`
	To    common.Address `abi:"to"`
	Value *big.Int       `abi:"value"`
	Gas   *big.Int       `abi:"gas"`
	Nonce *big.Int       `abi:"nonce"`
	Data  []byte         `abi:"data"`
}

// EncodeForwarderExecute ABI-encodes a call to:
//
//	MinimalForwarder.execute(ForwardRequest req, bytes signature)
//
// This is the calldata that the relayer wallet sends to the forwarder contract.
func EncodeForwarderExecute(req ForwardRequest, signature []byte) ([]byte, error) {
	abiReq := abiForwardRequest{
		From:  req.From,
		To:    req.To,
		Value: req.Value,
		Gas:   req.Gas,
		Nonce: req.Nonce,
		Data:  req.Data,
	}

	data, err := forwarderABI.Pack("execute", abiReq, signature)
	if err != nil {
		return nil, fmt.Errorf("abi pack execute: %w", err)
	}
	return data, nil
}

// EncodeForwarderVerify ABI-encodes a call to:
//
//	MinimalForwarder.verify(ForwardRequest req, bytes signature)
//
// Useful for dry-run verification before submitting.
func EncodeForwarderVerify(req ForwardRequest, signature []byte) ([]byte, error) {
	abiReq := abiForwardRequest{
		From:  req.From,
		To:    req.To,
		Value: req.Value,
		Gas:   req.Gas,
		Nonce: req.Nonce,
		Data:  req.Data,
	}

	data, err := forwarderABI.Pack("verify", abiReq, signature)
	if err != nil {
		return nil, fmt.Errorf("abi pack verify: %w", err)
	}
	return data, nil
}

// EncodeGetNonce ABI-encodes a call to:
//
//	MinimalForwarder.getNonce(address owner)
//
// Returns the current meta-tx nonce for the sender on the forwarder contract.
func EncodeGetNonce(owner common.Address) ([]byte, error) {
	data, err := forwarderABI.Pack("getNonce", owner)
	if err != nil {
		return nil, fmt.Errorf("abi pack getNonce: %w", err)
	}
	return data, nil
}

// DecodeGetNonceResult decodes the return value of getNonce().
func DecodeGetNonceResult(output []byte) (*big.Int, error) {
	results, err := forwarderABI.Unpack("getNonce", output)
	if err != nil {
		return nil, fmt.Errorf("abi unpack getNonce: %w", err)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("no results from getNonce")
	}
	nonce, ok := results[0].(*big.Int)
	if !ok {
		return nil, fmt.Errorf("unexpected getNonce return type")
	}
	return nonce, nil
}
