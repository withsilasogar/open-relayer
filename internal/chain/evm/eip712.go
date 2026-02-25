package evm

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/math"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

// ForwardRequest represents an ERC-2771 MinimalForwarder.ForwardRequest.
type ForwardRequest struct {
	From  common.Address
	To    common.Address
	Value *big.Int
	Gas   *big.Int
	Nonce *big.Int
	Data  []byte
}

// EIP712Domain defines the domain separator parameters for the forwarder contract.
type EIP712Domain struct {
	Name              string
	Version           string
	ChainID           *big.Int
	VerifyingContract common.Address
}

// DefaultForwarderDomain returns the EIP-712 domain used by OpenZeppelin's
// MinimalForwarder. Adjust Name/Version if you deploy a custom forwarder.
func DefaultForwarderDomain(chainID *big.Int, forwarderAddress common.Address) EIP712Domain {
	return EIP712Domain{
		Name:              "MinimalForwarder",
		Version:           "0.0.1",
		ChainID:           chainID,
		VerifyingContract: forwarderAddress,
	}
}

// typedData builds the full EIP-712 TypedData structure for a ForwardRequest.
func typedData(domain EIP712Domain, req ForwardRequest) apitypes.TypedData {
	return apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": {
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
				{Name: "verifyingContract", Type: "address"},
			},
			"ForwardRequest": {
				{Name: "from", Type: "address"},
				{Name: "to", Type: "address"},
				{Name: "value", Type: "uint256"},
				{Name: "gas", Type: "uint256"},
				{Name: "nonce", Type: "uint256"},
				{Name: "data", Type: "bytes"},
			},
		},
		PrimaryType: "ForwardRequest",
		Domain: apitypes.TypedDataDomain{
			Name:              domain.Name,
			Version:           domain.Version,
			ChainId:           (*math.HexOrDecimal256)(domain.ChainID),
			VerifyingContract: domain.VerifyingContract.Hex(),
		},
		Message: apitypes.TypedDataMessage{
			"from":  req.From.Hex(),
			"to":    req.To.Hex(),
			"value": req.Value.String(),
			"gas":   req.Gas.String(),
			"nonce": req.Nonce.String(),
			"data":  req.Data,
		},
	}
}

// HashForwardRequest computes the EIP-712 hash that the user must sign.
// This is the digest that gets passed to ecrecover / VerifySignature.
func HashForwardRequest(domain EIP712Domain, req ForwardRequest) ([]byte, error) {
	td := typedData(domain, req)

	domainSep, err := td.HashStruct("EIP712Domain", td.Domain.Map())
	if err != nil {
		return nil, fmt.Errorf("hash domain separator: %w", err)
	}

	msgHash, err := td.HashStruct(td.PrimaryType, td.Message)
	if err != nil {
		return nil, fmt.Errorf("hash message: %w", err)
	}

	// EIP-712: "\x19\x01" ‖ domainSeparator ‖ hashStruct(message)
	raw := []byte{0x19, 0x01}
	raw = append(raw, domainSep...)
	raw = append(raw, msgHash...)

	return ethcrypto.Keccak256(raw), nil
}

// VerifyForwardRequestSignature recovers the signer from an EIP-712 signature
// and checks it matches the expected sender address.
func VerifyForwardRequestSignature(
	domain EIP712Domain,
	req ForwardRequest,
	signature []byte,
) (common.Address, error) {
	if len(signature) != 65 {
		return common.Address{}, fmt.Errorf("invalid signature length: %d, expected 65", len(signature))
	}

	digest, err := HashForwardRequest(domain, req)
	if err != nil {
		return common.Address{}, fmt.Errorf("hash forward request: %w", err)
	}

	// Normalize V value.
	// Ethereum personal_sign uses V = {27, 28}; ecrecover expects {0, 1}.
	sig := make([]byte, 65)
	copy(sig, signature)
	if sig[64] >= 27 {
		sig[64] -= 27
	}

	pubKey, err := ethcrypto.Ecrecover(digest, sig)
	if err != nil {
		return common.Address{}, fmt.Errorf("ecrecover: %w", err)
	}

	pubKeyECDSA, err := ethcrypto.UnmarshalPubkey(pubKey)
	if err != nil {
		return common.Address{}, fmt.Errorf("unmarshal pubkey: %w", err)
	}

	recovered := ethcrypto.PubkeyToAddress(*pubKeyECDSA)
	return recovered, nil
}

// ValidateForwardRequestSignature is a convenience that verifies the signature
// AND asserts the recovered address matches req.From.
func ValidateForwardRequestSignature(
	domain EIP712Domain,
	req ForwardRequest,
	signature []byte,
) error {
	recovered, err := VerifyForwardRequestSignature(domain, req, signature)
	if err != nil {
		return err
	}

	if recovered != req.From {
		return fmt.Errorf(
			"signature mismatch: recovered %s, expected %s",
			recovered.Hex(), req.From.Hex(),
		)
	}

	return nil
}
