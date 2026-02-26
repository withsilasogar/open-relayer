package handler

import (
	"encoding/json"
	"net/http"

	"github.com/rev/relayer/internal/middleware"
	"github.com/rev/relayer/internal/service"
)

type RelayHandler struct {
	relayService *service.RelayService
}

func NewRelayHandler(relayService *service.RelayService) *RelayHandler {
	return &RelayHandler{relayService: relayService}
}

func (h *RelayHandler) SubmitRelay(w http.ResponseWriter, r *http.Request) {
	tenant := middleware.TenantFromContext(r.Context())
	if tenant == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req service.RelayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Accept idempotency key from header (preferred) or JSON body.
	// Header takes precedence — this follows the Stripe convention.
	if headerKey := r.Header.Get("Idempotency-Key"); headerKey != "" {
		req.IdempotencyKey = headerKey
	}

	if req.ChainID == 0 {
		writeError(w, http.StatusBadRequest, "chain_id is required")
		return
	}
	if req.TargetAddress == "" {
		writeError(w, http.StatusBadRequest, "target is required")
		return
	}
	if req.CallData == "" {
		writeError(w, http.StatusBadRequest, "data is required")
		return
	}
	if req.SenderAddress == "" {
		writeError(w, http.StatusBadRequest, "sender is required")
		return
	}
	if req.Signature == "" {
		writeError(w, http.StatusBadRequest, "signature is required")
		return
	}

	resp, err := h.relayService.SubmitRelay(r.Context(), tenant.ID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(resp)
}
