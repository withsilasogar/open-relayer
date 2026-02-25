package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rev/relayer/internal/middleware"
	"github.com/rev/relayer/internal/models"
	"github.com/rev/relayer/internal/service"
)

type TransactionHandler struct {
	txService *service.TransactionService
}

func NewTransactionHandler(txService *service.TransactionService) *TransactionHandler {
	return &TransactionHandler{txService: txService}
}

type TransactionResponse struct {
	ID          uuid.UUID `json:"id"`
	Status      string    `json:"status"`
	TxHash      *string   `json:"tx_hash,omitempty"`
	BlockNumber *int64    `json:"block_number,omitempty"`
	GasUsed     *int64    `json:"gas_used,omitempty"`
	Error       *string   `json:"error,omitempty"`
	CreatedAt   string    `json:"created_at"`
	ConfirmedAt *string   `json:"confirmed_at,omitempty"`
}

func (h *TransactionHandler) GetTransaction(w http.ResponseWriter, r *http.Request) {
	tenant := middleware.TenantFromContext(r.Context())
	if tenant == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid transaction id")
		return
	}

	tx, err := h.txService.GetTransaction(r.Context(), tenant.ID, txID)
	if err != nil {
		writeError(w, http.StatusNotFound, "transaction not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(toTransactionResponse(tx))
}

func (h *TransactionHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	tenant := middleware.TenantFromContext(r.Context())
	if tenant == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	filter := models.TransactionFilter{}

	if s := r.URL.Query().Get("status"); s != "" {
		status := models.TxStatus(s)
		filter.Status = &status
	}
	if c := r.URL.Query().Get("chain_id"); c != "" {
		chainID, err := uuid.Parse(c)
		if err == nil {
			filter.ChainID = &chainID
		}
	}
	if l := r.URL.Query().Get("limit"); l != "" {
		limit, err := strconv.Atoi(l)
		if err == nil {
			filter.Limit = limit
		}
	}
	if c := r.URL.Query().Get("cursor"); c != "" {
		cursor, err := uuid.Parse(c)
		if err == nil {
			filter.Cursor = &cursor
		}
	}

	txs, err := h.txService.ListTransactions(r.Context(), tenant.ID, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list transactions")
		return
	}

	responses := make([]TransactionResponse, len(txs))
	for i := range txs {
		responses[i] = toTransactionResponse(&txs[i])
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"transactions": responses,
		"count":        len(responses),
	})
}

func toTransactionResponse(tx *models.Transaction) TransactionResponse {
	resp := TransactionResponse{
		ID:          tx.ID,
		Status:      string(tx.Status),
		TxHash:      tx.TxHash,
		BlockNumber: tx.BlockNumber,
		GasUsed:     tx.GasUsed,
		Error:       tx.ErrorMessage,
		CreatedAt:   tx.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}

	if tx.ConfirmedAt != nil {
		s := tx.ConfirmedAt.UTC().Format("2006-01-02T15:04:05Z")
		resp.ConfirmedAt = &s
	}

	// Use Solana signature if present
	if tx.SolanaSignature != nil && tx.TxHash == nil {
		resp.TxHash = tx.SolanaSignature
	}

	return resp
}
