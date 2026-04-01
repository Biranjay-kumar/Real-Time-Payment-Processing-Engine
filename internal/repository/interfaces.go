package repository

import (
	"context"

	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/biranjay/payment-engine/internal/user"
	"github.com/biranjay/payment-engine/internal/wallet"
	"github.com/biranjay/payment-engine/internal/webhook"
	"github.com/google/uuid"
)

// UserRepository defines persistence operations for users.
type UserRepository interface {
	Create(ctx context.Context, user *user.User) error
	GetByEmail(ctx context.Context, email string) (*user.User, error)
	GetByID(ctx context.Context, id uuid.UUID) (*user.User, error)
}

// WalletRepository defines persistence operations for wallets.
type WalletRepository interface {
	GetByUserID(ctx context.Context, userID uuid.UUID) (*wallet.Wallet, error)
	CreateForUser(ctx context.Context, userID uuid.UUID) (*wallet.Wallet, error)
	// Transfer atomically debits sender and credits receiver inside a DB transaction.
	Transfer(ctx context.Context, senderID, receiverID uuid.UUID, amount float64) error
}

// PaymentRepository defines persistence operations for payments.
type PaymentRepository interface {
	Create(ctx context.Context, p *payment.Payment) error
	GetByID(ctx context.Context, id uuid.UUID) (*payment.Payment, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*payment.Payment, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status payment.Status) error
}

// IdempotencyRepository persists and retrieves idempotency responses.
type IdempotencyRepository interface {
	Store(ctx context.Context, key string, response []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
}

// PaymentRequestRepository manages QR payment requests.
type PaymentRequestRepository interface {
	Create(ctx context.Context, pr *payment.PaymentRequest) error
	GetByID(ctx context.Context, id uuid.UUID) (*payment.PaymentRequest, error)
	MarkPaid(ctx context.Context, id uuid.UUID) error
}

// WebhookRepository manages webhooks and their deliveries.
type WebhookRepository interface {
	Create(ctx context.Context, wh *webhook.Webhook) error
	GetByUserID(ctx context.Context, userID uuid.UUID) ([]*webhook.Webhook, error)
	GetActiveByUserID(ctx context.Context, userID uuid.UUID) ([]*webhook.Webhook, error)
	CreateDelivery(ctx context.Context, d *webhook.WebhookDelivery) error
	UpdateDelivery(ctx context.Context, d *webhook.WebhookDelivery) error
	GetPendingRetries(ctx context.Context) ([]*webhook.WebhookDelivery, error)
	GetDeliveryWithWebhook(ctx context.Context, deliveryID uuid.UUID) (*webhook.WebhookDelivery, *webhook.Webhook, error)
}
