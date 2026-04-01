package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type paymentRepository struct {
	db *pgxpool.Pool
}

// NewPaymentRepository creates a SQL-backed PaymentRepository.
func NewPaymentRepository(db *pgxpool.Pool) PaymentRepository {
	return &paymentRepository{db: db}
}

func (r *paymentRepository) Create(ctx context.Context, p *payment.Payment) error {
	query := `
		INSERT INTO payments (id, sender_id, receiver_id, amount, status, idempotency_key, description, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
	`
	_, err := r.db.Exec(ctx, query,
		p.ID, p.SenderID, p.ReceiverID, p.Amount, p.Status, p.IdempotencyKey, p.Description,
	)
	if err != nil {
		return fmt.Errorf("create payment: %w", err)
	}
	return nil
}

func (r *paymentRepository) GetByID(ctx context.Context, id uuid.UUID) (*payment.Payment, error) {
	query := `
		SELECT id, sender_id, receiver_id, amount, status, idempotency_key, description, created_at, updated_at
		FROM payments WHERE id = $1
	`
	return r.scanPayment(r.db.QueryRow(ctx, query, id))
}

func (r *paymentRepository) GetByIdempotencyKey(ctx context.Context, key string) (*payment.Payment, error) {
	query := `
		SELECT id, sender_id, receiver_id, amount, status, idempotency_key, description, created_at, updated_at
		FROM payments WHERE idempotency_key = $1
	`
	return r.scanPayment(r.db.QueryRow(ctx, query, key))
}

func (r *paymentRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status payment.Status) error {
	query := `UPDATE payments SET status = $1, updated_at = NOW() WHERE id = $2`
	_, err := r.db.Exec(ctx, query, status, id)
	if err != nil {
		return fmt.Errorf("update payment status: %w", err)
	}
	return nil
}

func (r *paymentRepository) scanPayment(row pgx.Row) (*payment.Payment, error) {
	p := &payment.Payment{}
	err := row.Scan(
		&p.ID, &p.SenderID, &p.ReceiverID, &p.Amount,
		&p.Status, &p.IdempotencyKey, &p.Description,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan payment: %w", err)
	}
	return p, nil
}
