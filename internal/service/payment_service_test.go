package service_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/biranjay/payment-engine/internal/service"
	"github.com/biranjay/payment-engine/internal/testutil"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupRedis(t *testing.T) (*redis.Client, func()) {
	t.Helper()
	mr, err := miniredis.Run()
	require.NoError(t, err)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	return client, func() {
		_ = client.Close()
		mr.Close()
	}
}

func TestPaymentService_CreatePayment(t *testing.T) {
	senderID := uuid.New()
	receiverID := uuid.New()

	existingPayment := &payment.Payment{
		ID:             uuid.New(),
		SenderID:       senderID,
		ReceiverID:     receiverID,
		Amount:         25.0,
		Status:         payment.StatusCreated,
		IdempotencyKey: "dup-key",
	}

	cachedBytes, err := json.Marshal(existingPayment)
	require.NoError(t, err)

	tests := []struct {
		name        string
		req         service.CreatePaymentRequest
		setup       func(*testutil.MockIdempotencyRepo, *testutil.MockPaymentRepo)
		wantErr     string
		wantStatus  payment.Status
		wantSameID  bool
		checkStored bool
	}{
		{
			name: "duplicate idempotency key returns cached payment",
			req: service.CreatePaymentRequest{
				SenderID:       senderID,
				ReceiverID:     receiverID,
				Amount:         99.0,
				IdempotencyKey: "dup-key",
			},
			setup: func(idem *testutil.MockIdempotencyRepo, _ *testutil.MockPaymentRepo) {
				idem.Keys["dup-key"] = cachedBytes
			},
			wantStatus: payment.StatusCreated,
			wantSameID: true,
		},
		{
			name: "zero amount rejected",
			req: service.CreatePaymentRequest{
				SenderID:       senderID,
				ReceiverID:     receiverID,
				Amount:         0,
				IdempotencyKey: "key-zero",
			},
			wantErr: "amount must be positive",
		},
		{
			name: "negative amount rejected",
			req: service.CreatePaymentRequest{
				SenderID:       senderID,
				ReceiverID:     receiverID,
				Amount:         -10.5,
				IdempotencyKey: "key-neg",
			},
			wantErr: "amount must be positive",
		},
		{
			name: "huge amount accepted",
			req: service.CreatePaymentRequest{
				SenderID:       senderID,
				ReceiverID:     receiverID,
				Amount:         1e15,
				IdempotencyKey: "key-huge",
			},
			wantStatus:  payment.StatusCreated,
			checkStored: true,
		},
		{
			name: "self transfer rejected",
			req: service.CreatePaymentRequest{
				SenderID:       senderID,
				ReceiverID:     senderID,
				Amount:         10,
				IdempotencyKey: "key-self",
			},
			wantErr: "sender and receiver must be different",
		},
		{
			name: "happy path creates payment and stores idempotency",
			req: service.CreatePaymentRequest{
				SenderID:       senderID,
				ReceiverID:     receiverID,
				Amount:         50.0,
				IdempotencyKey: "key-ok",
				Description:    "test payment",
			},
			wantStatus:  payment.StatusCreated,
			checkStored: true,
		},
		{
			name: "persist failure surfaces error",
			req: service.CreatePaymentRequest{
				SenderID:       senderID,
				ReceiverID:     receiverID,
				Amount:         10,
				IdempotencyKey: "key-fail",
			},
			setup: func(_ *testutil.MockIdempotencyRepo, pay *testutil.MockPaymentRepo) {
				pay.CreateFn = func(ctx context.Context, p *payment.Payment) error {
					return assert.AnError
				}
			},
			wantErr: "persist payment",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			redisClient, cleanup := setupRedis(t)
			defer cleanup()

			idemRepo := testutil.NewMockIdempotencyRepo()
			payRepo := testutil.NewMockPaymentRepo()
			if tt.setup != nil {
				tt.setup(idemRepo, payRepo)
			}

			svc := service.NewPaymentService(payRepo, idemRepo, redisClient)
			got, err := svc.CreatePayment(context.Background(), tt.req)

			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tt.wantStatus, got.Status)
			assert.Equal(t, tt.req.IdempotencyKey, got.IdempotencyKey)

			if tt.wantSameID {
				assert.Equal(t, existingPayment.ID, got.ID)
				assert.Equal(t, existingPayment.Amount, got.Amount)
			} else {
				assert.Equal(t, tt.req.Amount, got.Amount)
			}

			if tt.checkStored {
				stored, ok := idemRepo.Keys[tt.req.IdempotencyKey]
				assert.True(t, ok, "idempotency key should be stored")
				assert.NotEmpty(t, stored)
			}
		})
	}
}

func TestPaymentService_CreatePayment_EnqueuesJob(t *testing.T) {
	redisClient, cleanup := setupRedis(t)
	defer cleanup()

	senderID := uuid.New()
	receiverID := uuid.New()
	svc := service.NewPaymentService(
		testutil.NewMockPaymentRepo(),
		testutil.NewMockIdempotencyRepo(),
		redisClient,
	)

	_, err := svc.CreatePayment(context.Background(), service.CreatePaymentRequest{
		SenderID:       senderID,
		ReceiverID:     receiverID,
		Amount:         15,
		IdempotencyKey: "enqueue-key",
	})
	require.NoError(t, err)

	queueLen, err := redisClient.LLen(context.Background(), "payments_queue").Result()
	require.NoError(t, err)
	assert.Equal(t, int64(1), queueLen)
}
