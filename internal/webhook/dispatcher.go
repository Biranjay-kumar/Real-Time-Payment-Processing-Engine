package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

const maxAttempts = 5

// webhookStore is a local interface to avoid import cycles with the repository package.
type webhookStore interface {
	GetActiveByUserID(ctx context.Context, userID uuid.UUID) ([]*Webhook, error)
	CreateDelivery(ctx context.Context, d *WebhookDelivery) error
	UpdateDelivery(ctx context.Context, d *WebhookDelivery) error
}

// Dispatcher sends webhook payloads with HMAC-SHA256 signatures.
type Dispatcher struct {
	store      webhookStore
	httpClient *http.Client
	logger     *zap.Logger
}

// NewDispatcher creates a webhook Dispatcher.
func NewDispatcher(store webhookStore, logger *zap.Logger) *Dispatcher {
	return &Dispatcher{
		store:      store,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		logger:     logger,
	}
}

// Dispatch sends a payment event to all active webhooks registered by the payment's receiver.
func (d *Dispatcher) Dispatch(ctx context.Context, receiverID uuid.UUID, paymentID uuid.UUID, payload []byte) {
	webhooks, err := d.store.GetActiveByUserID(ctx, receiverID)
	if err != nil {
		d.logger.Error("fetch webhooks", zap.Error(err))
		return
	}

	for _, wh := range webhooks {
		delivery := &WebhookDelivery{
			ID:        uuid.New(),
			WebhookID: wh.ID,
			PaymentID: paymentID,
			Status:    DeliveryPending,
		}
		if err := d.store.CreateDelivery(ctx, delivery); err != nil {
			d.logger.Error("create delivery record", zap.Error(err))
			continue
		}

		// Attempt delivery in a goroutine (detached from request context).
		go d.send(context.Background(), delivery, wh, payload)
	}
}

func (d *Dispatcher) send(ctx context.Context, delivery *WebhookDelivery, wh *Webhook, payload []byte) {
	sig := computeHMAC(payload, wh.SecretKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(payload))
	if err != nil {
		d.recordFailure(ctx, delivery, 0, fmt.Sprintf("build request: %v", err))
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", "sha256="+sig)
	req.Header.Set("X-Payment-ID", delivery.PaymentID.String())

	now := time.Now()
	resp, err := d.httpClient.Do(req)
	delivery.LastAttemptAt = &now
	delivery.AttemptCount++

	if err != nil {
		d.recordFailure(ctx, delivery, 0, err.Error())
		return
	}
	defer resp.Body.Close()

	code := resp.StatusCode
	delivery.ResponseCode = &code
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		delivery.Status = DeliverySuccess
		d.logger.Info("webhook delivered", zap.String("url", wh.URL), zap.Int("status", resp.StatusCode))
	} else {
		d.recordFailure(ctx, delivery, code, fmt.Sprintf("non-2xx status: %d", code))
		return
	}

	_ = d.store.UpdateDelivery(ctx, delivery)
}

func (d *Dispatcher) recordFailure(ctx context.Context, delivery *WebhookDelivery, code int, errMsg string) {
	delivery.Status = DeliveryFailed
	delivery.ErrorMessage = errMsg
	if code != 0 {
		delivery.ResponseCode = &code
	}
	if delivery.AttemptCount < maxAttempts {
		backoff := time.Duration(1<<uint(delivery.AttemptCount)) * time.Minute
		next := time.Now().Add(backoff)
		delivery.NextRetryAt = &next
	}
	_ = d.store.UpdateDelivery(ctx, delivery)
}

// computeHMAC returns hex-encoded HMAC-SHA256 of payload using the webhook secret.
func computeHMAC(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}
