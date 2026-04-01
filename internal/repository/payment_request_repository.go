package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type paymentRequestRepository struct {
	db *pgxpool.Pool
}

// NewPaymentRequestRepository creates a SQL-backed PaymentRequestRepository.
func NewPaymentRequestRepository(db *pgxpool.Pool) PaymentRequestRepository {
	return &paymentRequestRepository{db: db}
}

func (r *paymentRequestRepository) Create(ctx context.Context, pr *payment.PaymentRequest) error {
	query := `
		INSERT INTO payment_requests (id, receiver_id, amount, description, status, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
	`
	_, err := r.db.Exec(ctx, query,
		pr.ID, pr.ReceiverID, pr.Amount, pr.Description, pr.Status, pr.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("create payment request: %w", err)
	}
	return nil
}

func (r *paymentRequestRepository) GetByID(ctx context.Context, id uuid.UUID) (*payment.PaymentRequest, error) {
	query := `
		SELECT id, receiver_id, amount, description, status, expires_at, created_at
		FROM payment_requests WHERE id = $1
	`
	pr := &payment.PaymentRequest{}
	err := r.db.QueryRow(ctx, query, id).Scan(
		&pr.ID, &pr.ReceiverID, &pr.Amount, &pr.Description,
		&pr.Status, &pr.ExpiresAt, &pr.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get payment request: %w", err)
	}
	// Auto-expire if past deadline.
	if time.Now().After(pr.ExpiresAt) && pr.Status == "PENDING" {
		pr.Status = "EXPIRED"
	}
	return pr, nil
}

func (r *paymentRequestRepository) MarkPaid(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE payment_requests SET status = 'PAID' WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("mark paid: %w", err)
	}
	return nil
}
