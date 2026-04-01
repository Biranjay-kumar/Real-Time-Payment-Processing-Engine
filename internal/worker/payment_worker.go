package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/biranjay/payment-engine/internal/repository"
	"github.com/biranjay/payment-engine/internal/service"
	webhookpkg "github.com/biranjay/payment-engine/internal/webhook"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

const paymentQueueKey = "payments_queue"

// PaymentWorker dequeues payment jobs from Redis and processes them.
type PaymentWorker struct {
	redisClient   *redis.Client
	paymentRepo   repository.PaymentRepository
	walletRepo    repository.WalletRepository
	walletService *service.WalletService
	dispatcher    *webhookpkg.Dispatcher
	logger        *zap.Logger
}

// NewPaymentWorker creates a PaymentWorker.
func NewPaymentWorker(
	redisClient *redis.Client,
	paymentRepo repository.PaymentRepository,
	walletRepo repository.WalletRepository,
	walletService *service.WalletService,
	dispatcher *webhookpkg.Dispatcher,
	logger *zap.Logger,
) *PaymentWorker {
	return &PaymentWorker{
		redisClient:   redisClient,
		paymentRepo:   paymentRepo,
		walletRepo:    walletRepo,
		walletService: walletService,
		dispatcher:    dispatcher,
		logger:        logger,
	}
}

// processOne blocks on BLPOP for up to 2 seconds, then processes the job.
func (w *PaymentWorker) processOne(ctx context.Context) error {
	result, err := w.redisClient.BLPop(ctx, 2*time.Second, paymentQueueKey).Result()
	if err == redis.Nil {
		return nil // timeout — no jobs available
	}
	if err != nil {
		return fmt.Errorf("blpop: %w", err)
	}

	// result[0] = key name, result[1] = payload
	var job payment.QueueJob
	if err := json.Unmarshal([]byte(result[1]), &job); err != nil {
		return fmt.Errorf("unmarshal job: %w", err)
	}

	return w.processPayment(ctx, job.PaymentID)
}

func (w *PaymentWorker) processPayment(ctx context.Context, paymentID uuid.UUID) error {
	// Mark as PROCESSING.
	if err := w.paymentRepo.UpdateStatus(ctx, paymentID, payment.StatusProcessing); err != nil {
		return err
	}

	p, err := w.paymentRepo.GetByID(ctx, paymentID)
	if err != nil || p == nil {
		return fmt.Errorf("payment not found: %s", paymentID)
	}

	// Atomic DB transfer.
	if err := w.walletRepo.Transfer(ctx, p.SenderID, p.ReceiverID, p.Amount); err != nil {
		w.logger.Error("transfer failed", zap.String("payment_id", paymentID.String()), zap.Error(err))
		_ = w.paymentRepo.UpdateStatus(ctx, paymentID, payment.StatusFailed)
		return nil // don't re-queue
	}

	// Invalidate cached balances for both parties.
	w.walletService.InvalidateCache(ctx, p.SenderID)
	w.walletService.InvalidateCache(ctx, p.ReceiverID)

	// Mark SUCCESS.
	if err := w.paymentRepo.UpdateStatus(ctx, paymentID, payment.StatusSuccess); err != nil {
		return err
	}

	// Trigger webhook for receiver.
	eventPayload, _ := json.Marshal(map[string]any{
		"event":      "payment.success",
		"payment_id": paymentID.String(),
		"amount":     p.Amount,
		"sender_id":  p.SenderID.String(),
	})
	w.dispatcher.Dispatch(ctx, p.ReceiverID, paymentID, eventPayload)

	w.logger.Info("payment processed",
		zap.String("payment_id", paymentID.String()),
		zap.Float64("amount", p.Amount),
	)
	return nil
}

// Pool manages N concurrent payment workers.
type Pool struct {
	worker      *PaymentWorker
	concurrency int
	logger      *zap.Logger
}

// NewPool creates a worker pool.
func NewPool(worker *PaymentWorker, concurrency int, logger *zap.Logger) *Pool {
	return &Pool{worker: worker, concurrency: concurrency, logger: logger}
}

// Start launches N goroutines and blocks until ctx is cancelled.
func (p *Pool) Start(ctx context.Context) {
	var wg sync.WaitGroup
	p.logger.Info("starting worker pool", zap.Int("concurrency", p.concurrency))

	for i := 0; i < p.concurrency; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			p.logger.Info("worker started", zap.Int("worker_id", id))
			for {
				select {
				case <-ctx.Done():
					p.logger.Info("worker stopped", zap.Int("worker_id", id))
					return
				default:
					if err := p.worker.processOne(ctx); err != nil {
						p.logger.Error("worker error", zap.Int("worker_id", id), zap.Error(err))
					}
				}
			}
		}(i)
	}

	wg.Wait()
	p.logger.Info("all workers stopped")
}
