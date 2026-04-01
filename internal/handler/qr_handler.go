package handler

import (
	"net/http"
	"time"

	"github.com/biranjay/payment-engine/internal/auth"
	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/biranjay/payment-engine/internal/repository"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// QRHandler handles payment request (QR code) operations.
type QRHandler struct {
	paymentRequestRepo repository.PaymentRequestRepository
}

// NewQRHandler creates a QRHandler.
func NewQRHandler(paymentRequestRepo repository.PaymentRequestRepository) *QRHandler {
	return &QRHandler{paymentRequestRepo: paymentRequestRepo}
}

// CreatePaymentRequest handles POST /api/v1/payment-requests.
// The client (e.g. a merchant) creates a payment request that can be shared as a QR code.
func (h *QRHandler) CreatePaymentRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var body struct {
		Amount           float64 `json:"amount"`
		Description      string  `json:"description"`
		ExpiresInSeconds int     `json:"expires_in_seconds"`
	}
	if err := decode(r, &body); err != nil || body.Amount <= 0 {
		respondError(w, http.StatusBadRequest, "amount must be positive")
		return
	}

	expiresIn := 15 * time.Minute
	if body.ExpiresInSeconds > 0 {
		expiresIn = time.Duration(body.ExpiresInSeconds) * time.Second
	}

	pr := &payment.PaymentRequest{
		ID:          uuid.New(),
		ReceiverID:  userID,
		Amount:      body.Amount,
		Description: body.Description,
		Status:      "PENDING",
		ExpiresAt:   time.Now().Add(expiresIn),
	}

	if err := h.paymentRequestRepo.Create(r.Context(), pr); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to create payment request")
		return
	}

	respond(w, http.StatusCreated, map[string]any{
		"payment_request": pr,
		"qr_url":          "/api/v1/payment-requests/" + pr.ID.String(),
	})
}

// GetPaymentRequest handles GET /api/v1/payment-requests/{id}.
func (h *QRHandler) GetPaymentRequest(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid payment request id")
		return
	}

	pr, err := h.paymentRequestRepo.GetByID(r.Context(), id)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if pr == nil {
		respondError(w, http.StatusNotFound, "payment request not found")
		return
	}

	respond(w, http.StatusOK, pr)
}
