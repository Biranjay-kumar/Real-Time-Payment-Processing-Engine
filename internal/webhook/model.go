package webhook

import (
	"time"

	"github.com/google/uuid"
)

// Webhook is a registered HTTP endpoint for a user.
type Webhook struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	URL       string    `json:"url"`
	SecretKey string    `json:"-"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

// DeliveryStatus tracks individual webhook send attempts.
type DeliveryStatus string

const (
	DeliveryPending DeliveryStatus = "PENDING"
	DeliverySuccess DeliveryStatus = "SUCCESS"
	DeliveryFailed  DeliveryStatus = "FAILED"
)

// WebhookDelivery records each attempt to deliver an event.
type WebhookDelivery struct {
	ID            uuid.UUID      `json:"id"`
	WebhookID     uuid.UUID      `json:"webhook_id"`
	PaymentID     uuid.UUID      `json:"payment_id"`
	Status        DeliveryStatus `json:"status"`
	AttemptCount  int            `json:"attempt_count"`
	LastAttemptAt *time.Time     `json:"last_attempt_at,omitempty"`
	NextRetryAt   *time.Time     `json:"next_retry_at,omitempty"`
	ResponseCode  *int           `json:"response_code,omitempty"`
	ErrorMessage  string         `json:"error_message,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
}
