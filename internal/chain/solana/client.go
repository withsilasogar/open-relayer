package solana

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"time"
)

// Client is a minimal Solana JSON-RPC client.
type Client struct {
	rpcURL     string
	httpClient *http.Client
	logger     *slog.Logger
}

func NewClient(rpcURL string, logger *slog.Logger) *Client {
	return &Client{
		rpcURL: rpcURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		logger: logger,
	}
}

type rpcRequest struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      int           `json:"id"`
	Method  string        `json:"method"`
	Params  []interface{} `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) call(ctx context.Context, method string, params []interface{}, result interface{}) error {
	body, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.rpcURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	var rpcResp rpcResponse
	if err := json.Unmarshal(respBody, &rpcResp); err != nil {
		return fmt.Errorf("unmarshal response: %w", err)
	}

	if rpcResp.Error != nil {
		return fmt.Errorf("rpc error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}

	if result != nil {
		if err := json.Unmarshal(rpcResp.Result, result); err != nil {
			return fmt.Errorf("unmarshal result: %w", err)
		}
	}

	return nil
}

// GetBalance returns the SOL balance of an address in lamports.
func (c *Client) GetBalance(ctx context.Context, address string) (*big.Int, error) {
	var result struct {
		Value uint64 `json:"value"`
	}

	err := c.call(ctx, "getBalance", []interface{}{address}, &result)
	if err != nil {
		return nil, fmt.Errorf("get balance: %w", err)
	}

	return big.NewInt(int64(result.Value)), nil
}

// SendRawTransaction submits a base64-encoded transaction.
func (c *Client) SendRawTransaction(ctx context.Context, txBase64 string) (string, error) {
	var signature string
	params := []interface{}{
		txBase64,
		map[string]interface{}{
			"encoding": "base64",
		},
	}

	err := c.call(ctx, "sendTransaction", params, &signature)
	if err != nil {
		return "", fmt.Errorf("send transaction: %w", err)
	}

	return signature, nil
}

type SignatureStatus struct {
	Slot               uint64  `json:"slot"`
	Confirmations      *uint64 `json:"confirmations"`
	Err                interface{} `json:"err"`
	ConfirmationStatus *string `json:"confirmationStatus"`
}

// GetSignatureStatuses checks the status of transaction signatures.
func (c *Client) GetSignatureStatuses(ctx context.Context, signatures []string) ([]SignatureStatus, error) {
	var result struct {
		Value []*SignatureStatus `json:"value"`
	}

	params := []interface{}{
		signatures,
		map[string]interface{}{
			"searchTransactionHistory": true,
		},
	}

	err := c.call(ctx, "getSignatureStatuses", params, &result)
	if err != nil {
		return nil, fmt.Errorf("get signature statuses: %w", err)
	}

	var statuses []SignatureStatus
	for _, s := range result.Value {
		if s != nil {
			statuses = append(statuses, *s)
		} else {
			statuses = append(statuses, SignatureStatus{})
		}
	}
	return statuses, nil
}

// GetRecentBlockhash returns a recent blockhash for transaction construction.
func (c *Client) GetRecentBlockhash(ctx context.Context) (string, error) {
	var result struct {
		Value struct {
			Blockhash string `json:"blockhash"`
		} `json:"value"`
	}

	err := c.call(ctx, "getLatestBlockhash", []interface{}{}, &result)
	if err != nil {
		return "", fmt.Errorf("get recent blockhash: %w", err)
	}

	return result.Value.Blockhash, nil
}

func (c *Client) Close() {
	// HTTP client doesn't need explicit close
}
