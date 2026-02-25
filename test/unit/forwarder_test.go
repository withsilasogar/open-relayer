package unit

import (
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"

	"github.com/rev/relayer/internal/chain/evm"
)

func TestEncodeForwarderExecute(t *testing.T) {
	req := evm.ForwardRequest{
		From:  common.HexToAddress("0x1111111111111111111111111111111111111111"),
		To:    common.HexToAddress("0x2222222222222222222222222222222222222222"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(100000),
		Nonce: big.NewInt(5),
		Data:  common.Hex2Bytes("12345678"),
	}

	signature := make([]byte, 65)
	for i := range signature {
		signature[i] = byte(i % 256)
	}

	encoded, err := evm.EncodeForwarderExecute(req, signature)
	if err != nil {
		t.Fatalf("EncodeForwarderExecute failed: %v", err)
	}

	// Verify it starts with the execute() function selector
	if len(encoded) < 4 {
		t.Fatalf("encoded data too short: %d bytes", len(encoded))
	}

	// Function selector for execute(ForwardRequest,bytes)
	// This is keccak256("execute((address,address,uint256,uint256,uint256,bytes),bytes)")[:4]
	// We can verify the selector by decoding
	const minimalForwarderABI = `[{"inputs":[{"components":[{"internalType":"address","name":"from","type":"address"},{"internalType":"address","name":"to","type":"address"},{"internalType":"uint256","name":"value","type":"uint256"},{"internalType":"uint256","name":"gas","type":"uint256"},{"internalType":"uint256","name":"nonce","type":"uint256"},{"internalType":"bytes","name":"data","type":"bytes"}],"internalType":"struct MinimalForwarder.ForwardRequest","name":"req","type":"tuple"},{"internalType":"bytes","name":"signature","type":"bytes"}],"name":"execute","outputs":[{"internalType":"bool","name":"","type":"bool"},{"internalType":"bytes","name":"","type":"bytes"}],"stateMutability":"payable","type":"function"}]`

	parsedABI, err := abi.JSON(strings.NewReader(minimalForwarderABI))
	if err != nil {
		t.Fatalf("parse ABI: %v", err)
	}

	method := parsedABI.Methods["execute"]
	expectedSelector := method.ID

	if !strings.EqualFold(common.Bytes2Hex(encoded[:4]), common.Bytes2Hex(expectedSelector)) {
		t.Errorf("function selector mismatch: got %s, want %s",
			common.Bytes2Hex(encoded[:4]),
			common.Bytes2Hex(expectedSelector),
		)
	}

	t.Logf("Encoded calldata: %d bytes, selector: 0x%s", len(encoded), common.Bytes2Hex(encoded[:4]))
}

func TestEncodeForwarderExecute_EmptyData(t *testing.T) {
	req := evm.ForwardRequest{
		From:  common.HexToAddress("0x1111"),
		To:    common.HexToAddress("0x2222"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(50000),
		Nonce: big.NewInt(0),
		Data:  []byte{}, // Empty data
	}

	sig := make([]byte, 65)

	encoded, err := evm.EncodeForwarderExecute(req, sig)
	if err != nil {
		t.Fatalf("EncodeForwarderExecute with empty data failed: %v", err)
	}

	if len(encoded) < 4 {
		t.Errorf("encoded should contain at least function selector")
	}
}

func TestEncodeForwarderExecute_LargeData(t *testing.T) {
	largeData := make([]byte, 10000)
	for i := range largeData {
		largeData[i] = byte(i % 256)
	}

	req := evm.ForwardRequest{
		From:  common.HexToAddress("0x1111"),
		To:    common.HexToAddress("0x2222"),
		Value: big.NewInt(0),
		Gas:   big.NewInt(500000),
		Nonce: big.NewInt(10),
		Data:  largeData,
	}

	sig := make([]byte, 65)

	encoded, err := evm.EncodeForwarderExecute(req, sig)
	if err != nil {
		t.Fatalf("EncodeForwarderExecute with large data failed: %v", err)
	}

	// Should be able to encode large calldata
	if len(encoded) < len(largeData) {
		t.Errorf("encoded data smaller than input data")
	}
}

func TestEncodeGetNonce(t *testing.T) {
	owner := common.HexToAddress("0x1234567890123456789012345678901234567890")

	encoded, err := evm.EncodeGetNonce(owner)
	if err != nil {
		t.Fatalf("EncodeGetNonce failed: %v", err)
	}

	// Should be 4 bytes (selector) + 32 bytes (address)
	if len(encoded) != 36 {
		t.Errorf("encoded length = %d, want 36", len(encoded))
	}
}
