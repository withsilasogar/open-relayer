package unit

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"

	"github.com/rev/relayer/internal/chain/evm"
)

func TestEIP712_ValidSignature(t *testing.T) {
	// Generate a test keypair
	privateKey, err := ethcrypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}
	signer := ethcrypto.PubkeyToAddress(privateKey.PublicKey)

	// Define domain and request
	forwarder := common.HexToAddress("0x1234567890123456789012345678901234567890")
	domain := evm.DefaultForwarderDomain(big.NewInt(1), forwarder)

	req := evm.ForwardRequest{
		From:  signer,
		To:    common.HexToAddress("0xabcdefabcdefabcdefabcdefabcdefabcdefabcd"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(100000),
		Nonce: big.NewInt(42),
		Data:  []byte{0x12, 0x34, 0x56, 0x78},
	}

	// Compute digest
	digest, err := evm.HashForwardRequest(domain, req)
	if err != nil {
		t.Fatalf("failed to hash request: %v", err)
	}

	if len(digest) != 32 {
		t.Errorf("digest length = %d, want 32", len(digest))
	}

	// Sign the digest
	sig, err := ethcrypto.Sign(digest, privateKey)
	if err != nil {
		t.Fatalf("failed to sign: %v", err)
	}

	// Signature should be 65 bytes (R, S, V)
	if len(sig) != 65 {
		t.Errorf("signature length = %d, want 65", len(sig))
	}

	// Verify signature
	recovered, err := evm.VerifyForwardRequestSignature(domain, req, sig)
	if err != nil {
		t.Fatalf("signature verification failed: %v", err)
	}

	if recovered != signer {
		t.Errorf("recovered address = %s, want %s", recovered.Hex(), signer.Hex())
	}

	// ValidateForwardRequestSignature should pass
	if err := evm.ValidateForwardRequestSignature(domain, req, sig); err != nil {
		t.Errorf("ValidateForwardRequestSignature failed: %v", err)
	}
}

func TestEIP712_WrongSigner(t *testing.T) {
	// User A signs
	keyA, _ := ethcrypto.GenerateKey()
	signerA := ethcrypto.PubkeyToAddress(keyA.PublicKey)

	// User B is different
	keyB, _ := ethcrypto.GenerateKey()
	signerB := ethcrypto.PubkeyToAddress(keyB.PublicKey)

	domain := evm.DefaultForwarderDomain(
		big.NewInt(1),
		common.HexToAddress("0x1234567890123456789012345678901234567890"),
	)

	// Request claims to be from User B
	req := evm.ForwardRequest{
		From:  signerB,
		To:    common.HexToAddress("0xabcdefabcdefabcdefabcdefabcdefabcdefabcd"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(100000),
		Nonce: big.NewInt(0),
		Data:  []byte{},
	}

	digest, _ := evm.HashForwardRequest(domain, req)

	// But User A signs it
	sig, _ := ethcrypto.Sign(digest, keyA)

	// ValidateForwardRequestSignature should fail (recovered != req.From)
	err := evm.ValidateForwardRequestSignature(domain, req, sig)
	if err == nil {
		t.Error("expected validation to fail when signer != req.From")
	}

	// But VerifyForwardRequestSignature should recover User A
	recovered, err := evm.VerifyForwardRequestSignature(domain, req, sig)
	if err != nil {
		t.Fatalf("signature verification failed: %v", err)
	}
	if recovered != signerA {
		t.Errorf("recovered = %s, want %s (signer A)", recovered.Hex(), signerA.Hex())
	}
}

func TestEIP712_DifferentChainId(t *testing.T) {
	privateKey, _ := ethcrypto.GenerateKey()
	signer := ethcrypto.PubkeyToAddress(privateKey.PublicKey)
	forwarder := common.HexToAddress("0x1234567890123456789012345678901234567890")

	req := evm.ForwardRequest{
		From:  signer,
		To:    common.HexToAddress("0xabcd"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(100000),
		Nonce: big.NewInt(0),
		Data:  []byte{},
	}

	// Sign for chainId 1
	domain1 := evm.DefaultForwarderDomain(big.NewInt(1), forwarder)
	digest1, _ := evm.HashForwardRequest(domain1, req)
	sig1, _ := ethcrypto.Sign(digest1, privateKey)

	// Try to verify on chainId 137
	domain137 := evm.DefaultForwarderDomain(big.NewInt(137), forwarder)

	err := evm.ValidateForwardRequestSignature(domain137, req, sig1)
	if err == nil {
		t.Error("expected validation to fail when chainId differs")
	}
}

func TestEIP712_DifferentNonce(t *testing.T) {
	privateKey, _ := ethcrypto.GenerateKey()
	signer := ethcrypto.PubkeyToAddress(privateKey.PublicKey)

	domain := evm.DefaultForwarderDomain(
		big.NewInt(1),
		common.HexToAddress("0x1234567890123456789012345678901234567890"),
	)

	reqNonce0 := evm.ForwardRequest{
		From:  signer,
		To:    common.HexToAddress("0xabcd"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(100000),
		Nonce: big.NewInt(0),
		Data:  []byte{0x12, 0x34},
	}

	// Sign with nonce=0
	digest0, _ := evm.HashForwardRequest(domain, reqNonce0)
	sig0, _ := ethcrypto.Sign(digest0, privateKey)

	// Try to use same signature with nonce=1
	reqNonce1 := reqNonce0
	reqNonce1.Nonce = big.NewInt(1)

	err := evm.ValidateForwardRequestSignature(domain, reqNonce1, sig0)
	if err == nil {
		t.Error("expected validation to fail when nonce is modified")
	}
}

func TestEIP712_InvalidSignatureLength(t *testing.T) {
	domain := evm.DefaultForwarderDomain(
		big.NewInt(1),
		common.HexToAddress("0x1234567890123456789012345678901234567890"),
	)

	req := evm.ForwardRequest{
		From:  common.HexToAddress("0xabcd"),
		To:    common.HexToAddress("0xef01"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(100000),
		Nonce: big.NewInt(0),
		Data:  []byte{},
	}

	// Invalid signature lengths
	testCases := []int{0, 32, 64, 66, 100}

	for _, length := range testCases {
		sig := make([]byte, length)
		_, err := evm.VerifyForwardRequestSignature(domain, req, sig)
		if err == nil {
			t.Errorf("expected error for signature length %d", length)
		}
	}
}
