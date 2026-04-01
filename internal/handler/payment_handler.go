package handler

import (
	"net/http"

	"github.com/biranjay/payment-engine/internal/auth"
	"github.com/biranjay/payment-engine/internal/ratelimiter"
	"github.com/biranjay/payment-engine/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// PaymentHandler handles payment HTTP requests.
type PaymentHandler struct {
	paymentService *service.PaymentService
	rateLimiter    ratelimiter.RateLimiter
}

// NewPaymentHandler creates a PaymentHandler.
func NewPaymentHandler(ps *service.PaymentService, rl ratelimiter.RateLimiter) *PaymentHandler {
	return &PaymentHandler{paymentService: ps, rateLimiter: rl}
}

// CreatePayment handles POST /api/v1/payments.
func (h *PaymentHandler) CreatePayment(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	// Rate limit per user.
	allowed, err := h.rateLimiter.Allow(r.Context(), userID.String())
	if err != nil || !allowed {
		respondError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	idempotencyKey := r.Header.Get("X-Idempotency-Key")
	if idempotencyKey == "" {
		respondError(w, http.StatusBadRequest, "X-Idempotency-Key header is required")
		return
	}

	var body struct {
		ReceiverID  string  `json:"receiver_id"`
		Amount      float64 `json:"amount"`
		Description string  `json:"description"`
	}
	if err := decode(r, &body); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	receiverID, err := uuid.Parse(body.ReceiverID)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid receiver_id")
		return
	}

	req := service.CreatePaymentRequest{
		SenderID:       userID,
		ReceiverID:     receiverID,
		Amount:         body.Amount,
		IdempotencyKey: idempotencyKey,
		Description:    body.Description,
	}

	p, err := h.paymentService.CreatePayment(r.Context(), req)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respond(w, http.StatusAccepted, p)
}

// GetPayment handles GET /api/v1/payments/{id}.
func (h *PaymentHandler) GetPayment(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid payment id")
		return
	}

	p, err := h.paymentService.GetPayment(r.Context(), id)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if p == nil {
		respondError(w, http.StatusNotFound, "payment not found")
		return
	}

	respond(w, http.StatusOK, p)
}
