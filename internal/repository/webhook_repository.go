package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	webhookdomain "github.com/biranjay/payment-engine/internal/webhook"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type webhookRepository struct {
	db *pgxpool.Pool
}

// NewWebhookRepository creates a SQL-backed WebhookRepository.
func NewWebhookRepository(db *pgxpool.Pool) WebhookRepository {
	return &webhookRepository{db: db}
}

func (r *webhookRepository) Create(ctx context.Context, wh *webhookdomain.Webhook) error {
	query := `
		INSERT INTO webhooks (id, user_id, url, secret_key, is_active, created_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
	`
	_, err := r.db.Exec(ctx, query, wh.ID, wh.UserID, wh.URL, wh.SecretKey, wh.IsActive)
	if err != nil {
		return fmt.Errorf("create webhook: %w", err)
	}
	return nil
}

func (r *webhookRepository) GetByUserID(ctx context.Context, userID uuid.UUID) ([]*webhookdomain.Webhook, error) {
	query := `SELECT id, user_id, url, secret_key, is_active, created_at FROM webhooks WHERE user_id = $1`
	return r.queryWebhooks(ctx, query, userID)
}

func (r *webhookRepository) GetActiveByUserID(ctx context.Context, userID uuid.UUID) ([]*webhookdomain.Webhook, error) {
	query := `SELECT id, user_id, url, secret_key, is_active, created_at FROM webhooks WHERE user_id = $1 AND is_active = true`
	return r.queryWebhooks(ctx, query, userID)
}

func (r *webhookRepository) queryWebhooks(ctx context.Context, query string, args ...any) ([]*webhookdomain.Webhook, error) {
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query webhooks: %w", err)
	}
	defer rows.Close()

	var webhooks []*webhookdomain.Webhook
	for rows.Next() {
		wh := &webhookdomain.Webhook{}
		if err := rows.Scan(&wh.ID, &wh.UserID, &wh.URL, &wh.SecretKey, &wh.IsActive, &wh.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan webhook: %w", err)
		}
		webhooks = append(webhooks, wh)
	}
	return webhooks, rows.Err()
}

func (r *webhookRepository) CreateDelivery(ctx context.Context, d *webhookdomain.WebhookDelivery) error {
	query := `
		INSERT INTO webhook_deliveries (id, webhook_id, payment_id, status, attempt_count, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
	`
	_, err := r.db.Exec(ctx, query, d.ID, d.WebhookID, d.PaymentID, d.Status, d.AttemptCount)
	if err != nil {
		return fmt.Errorf("create delivery: %w", err)
	}
	return nil
}

func (r *webhookRepository) UpdateDelivery(ctx context.Context, d *webhookdomain.WebhookDelivery) error {
	query := `
		UPDATE webhook_deliveries
		SET status = $1, attempt_count = $2, last_attempt_at = $3,
		    next_retry_at = $4, response_code = $5, error_message = $6, updated_at = NOW()
		WHERE id = $7
	`
	_, err := r.db.Exec(ctx, query,
		d.Status, d.AttemptCount, d.LastAttemptAt,
		d.NextRetryAt, d.ResponseCode, d.ErrorMessage, d.ID,
	)
	if err != nil {
		return fmt.Errorf("update delivery: %w", err)
	}
	return nil
}

func (r *webhookRepository) GetPendingRetries(ctx context.Context) ([]*webhookdomain.WebhookDelivery, error) {
	query := `
		SELECT id, webhook_id, payment_id, status, attempt_count,
		       last_attempt_at, next_retry_at, response_code, error_message,
		       created_at, updated_at
		FROM webhook_deliveries
		WHERE status = 'FAILED' AND attempt_count < 5
		  AND (next_retry_at IS NULL OR next_retry_at <= $1)
		ORDER BY next_retry_at ASC
		LIMIT 50
	`
	rows, err := r.db.Query(ctx, query, time.Now())
	if err != nil {
		return nil, fmt.Errorf("pending retries: %w", err)
	}
	defer rows.Close()

	var deliveries []*webhookdomain.WebhookDelivery
	for rows.Next() {
		d := &webhookdomain.WebhookDelivery{}
		if err := rows.Scan(
			&d.ID, &d.WebhookID, &d.PaymentID, &d.Status, &d.AttemptCount,
			&d.LastAttemptAt, &d.NextRetryAt, &d.ResponseCode, &d.ErrorMessage,
			&d.CreatedAt, &d.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan delivery: %w", err)
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

func (r *webhookRepository) GetDeliveryWithWebhook(ctx context.Context, deliveryID uuid.UUID) (*webhookdomain.WebhookDelivery, *webhookdomain.Webhook, error) {
	query := `
		SELECT d.id, d.webhook_id, d.payment_id, d.status, d.attempt_count,
		       d.last_attempt_at, d.next_retry_at, d.response_code, d.error_message,
		       d.created_at, d.updated_at,
		       w.id, w.user_id, w.url, w.secret_key, w.is_active, w.created_at
		FROM webhook_deliveries d
		JOIN webhooks w ON w.id = d.webhook_id
		WHERE d.id = $1
	`
	d := &webhookdomain.WebhookDelivery{}
	wh := &webhookdomain.Webhook{}
	err := r.db.QueryRow(ctx, query, deliveryID).Scan(
		&d.ID, &d.WebhookID, &d.PaymentID, &d.Status, &d.AttemptCount,
		&d.LastAttemptAt, &d.NextRetryAt, &d.ResponseCode, &d.ErrorMessage,
		&d.CreatedAt, &d.UpdatedAt,
		&wh.ID, &wh.UserID, &wh.URL, &wh.SecretKey, &wh.IsActive, &wh.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("get delivery with webhook: %w", err)
	}
	return d, wh, nil
}
