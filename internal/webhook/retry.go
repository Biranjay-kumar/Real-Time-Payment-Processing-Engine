package webhook

import (
	"bytes"
	"context"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// retryStore is the minimal interface the retry worker needs.
type retryStore interface {
	GetPendingRetries(ctx context.Context) ([]*WebhookDelivery, error)
	GetDeliveryWithWebhook(ctx context.Context, deliveryID interface{ String() string }) (*WebhookDelivery, *Webhook, error)
	UpdateDelivery(ctx context.Context, d *WebhookDelivery) error
}

// RetryWorker periodically polls for failed webhook deliveries and retries them.
type RetryWorker struct {
	store        webhookStore
	httpClient   *http.Client
	logger       *zap.Logger
	pollInterval time.Duration
}

// NewRetryWorker creates a RetryWorker.
func NewRetryWorker(store webhookStore, logger *zap.Logger) *RetryWorker {
	return &RetryWorker{
		store:        store,
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		logger:       logger,
		pollInterval: 1 * time.Minute,
	}
}

// Run starts the retry polling loop until ctx is cancelled.
func (w *RetryWorker) Run(ctx context.Context) {
	w.logger.Info("webhook retry worker started")
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			w.logger.Info("webhook retry worker stopped")
			return
		case <-ticker.C:
			w.processRetries(ctx)
		}
	}
}

// retryStoreExt extends webhookStore with the extra methods the retry worker needs.
type retryStoreExt interface {
	webhookStore
	GetPendingRetries(ctx context.Context) ([]*WebhookDelivery, error)
	GetDeliveryWithWebhookByID(ctx context.Context, deliveryID interface{ String() string }) (*WebhookDelivery, *Webhook, error)
}

func (w *RetryWorker) processRetries(ctx context.Context) {
	// Use a type assertion to check if extended methods are available.
	ext, ok := w.store.(interface {
		GetPendingRetries(ctx context.Context) ([]*WebhookDelivery, error)
	})
	if !ok {
		return
	}

	deliveries, err := ext.GetPendingRetries(ctx)
	if err != nil {
		w.logger.Error("fetch pending retries", zap.Error(err))
		return
	}

	for _, d := range deliveries {
		wh, err := w.getWebhookForDelivery(ctx, d)
		if err != nil || wh == nil {
			continue
		}

		payload := []byte(`{"event":"payment.retry","payment_id":"` + d.PaymentID.String() + `"}`)
		sig := computeHMAC(payload, wh.SecretKey)

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(payload))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Signature", "sha256="+sig)

		now := time.Now()
		resp, err := w.httpClient.Do(req)
		d.LastAttemptAt = &now
		d.AttemptCount++

		if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			d.Status = DeliveryFailed
			if d.AttemptCount < maxAttempts {
				backoff := time.Duration(1<<uint(d.AttemptCount)) * time.Minute
				next := time.Now().Add(backoff)
				d.NextRetryAt = &next
			}
			w.logger.Warn("retry failed", zap.String("delivery_id", d.ID.String()), zap.Int("attempt", d.AttemptCount))
		} else {
			d.Status = DeliverySuccess
			code := resp.StatusCode
			d.ResponseCode = &code
			w.logger.Info("retry succeeded", zap.String("delivery_id", d.ID.String()))
		}
		if resp != nil {
			resp.Body.Close()
		}
		_ = w.store.UpdateDelivery(ctx, d)
	}
}

// getWebhookForDelivery uses a type assertion to fetch the webhook for a delivery.
func (w *RetryWorker) getWebhookForDelivery(ctx context.Context, d *WebhookDelivery) (*Webhook, error) {
	type withGet interface {
		GetActiveByUserID(ctx context.Context, userID interface{ String() string }) ([]*Webhook, error)
	}
	// Fallback: find webhook from active list by matching webhook ID.
	webhooks, err := w.store.GetActiveByUserID(ctx, d.WebhookID)
	if err != nil {
		return nil, err
	}
	for _, wh := range webhooks {
		if wh.ID == d.WebhookID {
			return wh, nil
		}
	}
	return nil, nil
}
