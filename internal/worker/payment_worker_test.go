package worker

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/biranjay/payment-engine/internal/cache"
	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/biranjay/payment-engine/internal/service"
	"github.com/biranjay/payment-engine/internal/testutil"
	"github.com/biranjay/payment-engine/internal/wallet"
	webhookpkg "github.com/biranjay/payment-engine/internal/webhook"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func setupWorker(t *testing.T, walletRepo *testutil.MockWalletRepo) (*PaymentWorker, *testutil.MockPaymentRepo, *redis.Client) {
	t.Helper()

	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(func() { mr.Close() })

	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	l1, err := cache.NewLRUCache(64)
	require.NoError(t, err)
	l2 := cache.NewRedisCache(redisClient, time.Minute)
	walletSvc := service.NewWalletService(walletRepo, cache.NewTwoLayerCache(l1, l2))

	payRepo := testutil.NewMockPaymentRepo()
	dispatcher := webhookpkg.NewDispatcher(&testutil.MockWebhookStore{}, zap.NewNop())
	logger := zap.NewNop()

	worker := NewPaymentWorker(redisClient, payRepo, walletRepo, walletSvc, dispatcher, logger)
	return worker, payRepo, redisClient
}

func makeWallet(userID uuid.UUID, balance float64) *wallet.Wallet {
	return &wallet.Wallet{ID: uuid.New(), UserID: userID, Balance: balance}
}

func TestPaymentWorker_processPayment(t *testing.T) {
	senderID := uuid.New()
	receiverID := uuid.New()
	paymentID := uuid.New()

	tests := []struct {
		name       string
		setup      func(*testutil.MockWalletRepo, *testutil.MockPaymentRepo)
		wantStatus payment.Status
		wantErr    bool
	}{
		{
			name: "successful transfer marks payment SUCCESS",
			setup: func(walletRepo *testutil.MockWalletRepo, payRepo *testutil.MockPaymentRepo) {
				walletRepo.Wallets[senderID] = makeWallet(senderID, 500)
				walletRepo.Wallets[receiverID] = makeWallet(receiverID, 100)
				payRepo.Payments[paymentID] = &payment.Payment{
					ID: paymentID, SenderID: senderID, ReceiverID: receiverID, Amount: 50,
					Status: payment.StatusCreated,
				}
			},
			wantStatus: payment.StatusSuccess,
		},
		{
			name: "insufficient balance marks payment FAILED",
			setup: func(walletRepo *testutil.MockWalletRepo, payRepo *testutil.MockPaymentRepo) {
				walletRepo.Wallets[senderID] = makeWallet(senderID, 10)
				walletRepo.Wallets[receiverID] = makeWallet(receiverID, 0)
				payRepo.Payments[paymentID] = &payment.Payment{
					ID: paymentID, SenderID: senderID, ReceiverID: receiverID, Amount: 100,
					Status: payment.StatusCreated,
				}
			},
			wantStatus: payment.StatusFailed,
		},
		{
			name: "missing payment returns error",
			setup: func(_ *testutil.MockWalletRepo, _ *testutil.MockPaymentRepo) {
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			walletRepo := testutil.NewMockWalletRepo()
			worker, payRepo, _ := setupWorker(t, walletRepo)
			if tt.setup != nil {
				tt.setup(walletRepo, payRepo)
			}

			err := worker.processPayment(context.Background(), paymentID)
			if tt.wantErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			got, err := payRepo.GetByID(context.Background(), paymentID)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tt.wantStatus, got.Status)
		})
	}
}

func TestPaymentWorker_processOne(t *testing.T) {
	senderID := uuid.New()
	receiverID := uuid.New()
	paymentID := uuid.New()

	walletRepo := testutil.NewMockWalletRepo()
	walletRepo.Wallets[senderID] = makeWallet(senderID, 200)
	walletRepo.Wallets[receiverID] = makeWallet(receiverID, 0)

	worker, payRepo, redisClient := setupWorker(t, walletRepo)
	payRepo.Payments[paymentID] = &payment.Payment{
		ID: paymentID, SenderID: senderID, ReceiverID: receiverID, Amount: 75,
		Status: payment.StatusCreated,
	}

	jobBytes, err := json.Marshal(payment.QueueJob{PaymentID: paymentID})
	require.NoError(t, err)
	require.NoError(t, redisClient.RPush(context.Background(), paymentQueueKey, jobBytes).Err())

	err = worker.processOne(context.Background())
	require.NoError(t, err)

	got, err := payRepo.GetByID(context.Background(), paymentID)
	require.NoError(t, err)
	assert.Equal(t, payment.StatusSuccess, got.Status)
}

func TestPool_ProcessesJobsConcurrently(t *testing.T) {
	senderID := uuid.New()
	receiverID := uuid.New()

	walletRepo := testutil.NewMockWalletRepo()
	walletRepo.Wallets[senderID] = makeWallet(senderID, 10000)
	walletRepo.Wallets[receiverID] = makeWallet(receiverID, 0)

	worker, payRepo, redisClient := setupWorker(t, walletRepo)

	const jobCount = 10
	for i := 0; i < jobCount; i++ {
		pid := uuid.New()
		payRepo.Payments[pid] = &payment.Payment{
			ID: pid, SenderID: senderID, ReceiverID: receiverID, Amount: 10,
			Status: payment.StatusCreated,
		}
		jobBytes, _ := json.Marshal(payment.QueueJob{PaymentID: pid})
		require.NoError(t, redisClient.RPush(context.Background(), paymentQueueKey, jobBytes).Err())
	}

	var processed atomic.Int32
	worker.paymentRepo = &countingPaymentRepo{
		inner: payRepo,
		onSuccess: func() {
			processed.Add(1)
		},
	}

	pool := NewPool(worker, 3, zap.NewNop())
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		pool.Start(ctx)
		close(done)
	}()

	require.Eventually(t, func() bool {
		return processed.Load() == jobCount
	}, 5*time.Second, 50*time.Millisecond)

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("pool did not shut down in time")
	}

	assert.Equal(t, int32(jobCount), processed.Load())
}

type countingPaymentRepo struct {
	inner     *testutil.MockPaymentRepo
	onSuccess func()
}

func (c *countingPaymentRepo) Create(ctx context.Context, p *payment.Payment) error {
	return c.inner.Create(ctx, p)
}

func (c *countingPaymentRepo) GetByID(ctx context.Context, id uuid.UUID) (*payment.Payment, error) {
	return c.inner.GetByID(ctx, id)
}

func (c *countingPaymentRepo) GetByIdempotencyKey(ctx context.Context, key string) (*payment.Payment, error) {
	return c.inner.GetByIdempotencyKey(ctx, key)
}

func (c *countingPaymentRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status payment.Status) error {
	if status == payment.StatusSuccess && c.onSuccess != nil {
		c.onSuccess()
	}
	return c.inner.UpdateStatus(ctx, id, status)
}
