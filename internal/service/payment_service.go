package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/biranjay/payment-engine/internal/repository"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const paymentQueueKey = "payments_queue"

// CreatePaymentRequest is the input DTO for creating a payment.
type CreatePaymentRequest struct {
	SenderID       uuid.UUID `json:"sender_id"`
	ReceiverID     uuid.UUID `json:"receiver_id"`
	Amount         float64   `json:"amount"`
	IdempotencyKey string    `json:"idempotency_key"`
	Description    string    `json:"description"`
}

// PaymentService handles payment creation and retrieval.
type PaymentService struct {
	paymentRepo     repository.PaymentRepository
	idempotencyRepo repository.IdempotencyRepository
	redisClient     *redis.Client
}

// NewPaymentService creates a PaymentService.
func NewPaymentService(
	paymentRepo repository.PaymentRepository,
	idempotencyRepo repository.IdempotencyRepository,
	redisClient *redis.Client,
) *PaymentService {
	return &PaymentService{
		paymentRepo:     paymentRepo,
		idempotencyRepo: idempotencyRepo,
		redisClient:     redisClient,
	}
}

// CreatePayment handles idempotency, persists CREATED payment, and enqueues job.
func (s *PaymentService) CreatePayment(ctx context.Context, req CreatePaymentRequest) (*payment.Payment, error) {
	// 1. Idempotency check — return existing response if key was seen before.
	cached, err := s.idempotencyRepo.Get(ctx, req.IdempotencyKey)
	if err != nil {
		return nil, fmt.Errorf("idempotency check: %w", err)
	}
	if cached != nil {
		var existing payment.Payment
		if err := json.Unmarshal(cached, &existing); err == nil {
			return &existing, nil
		}
	}

	// 2. Validate basic input.
	if req.Amount <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}
	if req.SenderID == req.ReceiverID {
		return nil, fmt.Errorf("sender and receiver must be different")
	}

	// 3. Persist payment as CREATED.
	p := &payment.Payment{
		ID:             uuid.New(),
		SenderID:       req.SenderID,
		ReceiverID:     req.ReceiverID,
		Amount:         req.Amount,
		Status:         payment.StatusCreated,
		IdempotencyKey: req.IdempotencyKey,
		Description:    req.Description,
	}
	if err := s.paymentRepo.Create(ctx, p); err != nil {
		return nil, fmt.Errorf("persist payment: %w", err)
	}

	// 4. Push job to Redis queue (RPUSH → worker BLPOPs from left).
	job := payment.QueueJob{PaymentID: p.ID}
	jobBytes, _ := json.Marshal(job)
	if err := s.redisClient.RPush(ctx, paymentQueueKey, jobBytes).Err(); err != nil {
		// Log but do not fail — worker can pick it up via a retry sweep.
		_ = err
	}

	// 5. Store idempotency response for future duplicate requests.
	respBytes, _ := json.Marshal(p)
	_ = s.idempotencyRepo.Store(ctx, req.IdempotencyKey, respBytes)

	return p, nil
}

// GetPayment returns a payment by ID.
func (s *PaymentService) GetPayment(ctx context.Context, id uuid.UUID) (*payment.Payment, error) {
	p, err := s.paymentRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get payment: %w", err)
	}
	return p, nil
}
