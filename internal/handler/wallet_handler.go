package handler

import (
	"net/http"

	"github.com/biranjay/payment-engine/internal/auth"
	"github.com/biranjay/payment-engine/internal/service"
)

// WalletHandler handles wallet HTTP requests.
type WalletHandler struct {
	walletService *service.WalletService
}

// NewWalletHandler creates a WalletHandler.
func NewWalletHandler(ws *service.WalletService) *WalletHandler {
	return &WalletHandler{walletService: ws}
}

// GetBalance handles GET /api/v1/wallet/balance.
func (h *WalletHandler) GetBalance(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	wallet, err := h.walletService.GetBalance(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respond(w, http.StatusOK, wallet)
}
