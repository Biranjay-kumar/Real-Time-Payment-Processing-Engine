package payment

import (
	"time"

	"github.com/google/uuid"
)

// Status represents the lifecycle state of a payment.
type Status string

const (
	StatusCreated    Status = "CREATED"
	StatusProcessing Status = "PROCESSING"
	StatusSuccess    Status = "SUCCESS"
	StatusFailed     Status = "FAILED"
)

// Payment is the core domain entity for a wallet-to-wallet transfer.
type Payment struct {
	ID             uuid.UUID `json:"id"`
	SenderID       uuid.UUID `json:"sender_id"`
	ReceiverID     uuid.UUID `json:"receiver_id"`
	Amount         float64   `json:"amount"`
	Status         Status    `json:"status"`
	IdempotencyKey string    `json:"idempotency_key"`
	Description    string    `json:"description,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// PaymentRequest represents a QR-code-based payment request.
type PaymentRequest struct {
	ID          uuid.UUID `json:"id"`
	ReceiverID  uuid.UUID `json:"receiver_id"`
	Amount      float64   `json:"amount"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	ExpiresAt   time.Time `json:"expires_at"`
	CreatedAt   time.Time `json:"created_at"`
}

// QueueJob is the message pushed to the Redis queue for async processing.
type QueueJob struct {
	PaymentID uuid.UUID `json:"payment_id"`
}
