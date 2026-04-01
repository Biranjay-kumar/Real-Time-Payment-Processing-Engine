package handler

import (
	"net/http"

	"github.com/biranjay/payment-engine/internal/auth"
	"github.com/biranjay/payment-engine/internal/repository"
	webhookdomain "github.com/biranjay/payment-engine/internal/webhook"
	"github.com/google/uuid"
)

// WebhookHandler handles webhook registration requests.
type WebhookHandler struct {
	webhookRepo repository.WebhookRepository
}

// NewWebhookHandler creates a WebhookHandler.
func NewWebhookHandler(webhookRepo repository.WebhookRepository) *WebhookHandler {
	return &WebhookHandler{webhookRepo: webhookRepo}
}

// RegisterWebhook handles POST /api/v1/webhooks.
func (h *WebhookHandler) RegisterWebhook(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var body struct {
		URL       string `json:"url"`
		SecretKey string `json:"secret_key"`
	}
	if err := decode(r, &body); err != nil || body.URL == "" {
		respondError(w, http.StatusBadRequest, "url is required")
		return
	}

	wh := &webhookdomain.Webhook{
		ID:        uuid.New(),
		UserID:    userID,
		URL:       body.URL,
		SecretKey: body.SecretKey,
		IsActive:  true,
	}
	if err := h.webhookRepo.Create(r.Context(), wh); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to register webhook")
		return
	}

	respond(w, http.StatusCreated, wh)
}

// ListWebhooks handles GET /api/v1/webhooks.
func (h *WebhookHandler) ListWebhooks(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	webhooks, err := h.webhookRepo.GetByUserID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to fetch webhooks")
		return
	}

	respond(w, http.StatusOK, webhooks)
}
