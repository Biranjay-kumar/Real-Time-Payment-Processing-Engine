package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/biranjay/payment-engine/internal/auth"
	"github.com/biranjay/payment-engine/internal/handler"
	"github.com/biranjay/payment-engine/internal/service"
	"github.com/biranjay/payment-engine/internal/testutil"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockRateLimiter struct {
	allow bool
	err   error
}

func (m *mockRateLimiter) Allow(ctx context.Context, key string) (bool, error) {
	return m.allow, m.err
}

func setupPaymentHandler(t *testing.T) (*handler.PaymentHandler, uuid.UUID) {
	t.Helper()

	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(func() { mr.Close() })

	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	senderID := uuid.New()
	svc := service.NewPaymentService(
		testutil.NewMockPaymentRepo(),
		testutil.NewMockIdempotencyRepo(),
		redisClient,
	)
	return handler.NewPaymentHandler(svc, &mockRateLimiter{allow: true}), senderID
}

func withUser(req *http.Request, userID uuid.UUID) *http.Request {
	ctx := context.WithValue(req.Context(), auth.ContextKeyUserID, userID)
	return req.WithContext(ctx)
}

func TestPaymentHandler_CreatePayment(t *testing.T) {
	receiverID := uuid.New()

	tests := []struct {
		name           string
		body           string
		idempotencyKey string
		withUser       bool
		rateLimitAllow bool
		wantStatus     int
		wantErrMsg     string
	}{
		{
			name:           "missing idempotency key",
			body:           `{"receiver_id":"` + receiverID.String() + `","amount":10}`,
			idempotencyKey: "",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusBadRequest,
			wantErrMsg:     "X-Idempotency-Key",
		},
		{
			name:           "malformed JSON",
			body:           `{not valid json`,
			idempotencyKey: "key-1",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusBadRequest,
			wantErrMsg:     "invalid request body",
		},
		{
			name:           "missing receiver_id field",
			body:           `{"amount":10}`,
			idempotencyKey: "key-2",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusBadRequest,
			wantErrMsg:     "invalid receiver_id",
		},
		{
			name:           "invalid receiver_id format",
			body:           `{"receiver_id":"not-a-uuid","amount":10}`,
			idempotencyKey: "key-3",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusBadRequest,
			wantErrMsg:     "invalid receiver_id",
		},
		{
			name:           "zero amount rejected",
			body:           `{"receiver_id":"` + receiverID.String() + `","amount":0}`,
			idempotencyKey: "key-zero",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusBadRequest,
			wantErrMsg:     "amount must be positive",
		},
		{
			name:           "negative amount rejected",
			body:           `{"receiver_id":"` + receiverID.String() + `","amount":-5}`,
			idempotencyKey: "key-neg",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusBadRequest,
			wantErrMsg:     "amount must be positive",
		},
		{
			name:           "huge amount accepted",
			body:           `{"receiver_id":"` + receiverID.String() + `","amount":999999999999}`,
			idempotencyKey: "key-huge",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusAccepted,
		},
		{
			name:           "unauthorized without user context",
			body:           `{"receiver_id":"` + receiverID.String() + `","amount":10}`,
			idempotencyKey: "key-auth",
			withUser:       false,
			rateLimitAllow: true,
			wantStatus:     http.StatusUnauthorized,
			wantErrMsg:     "unauthorized",
		},
		{
			name:           "rate limit exceeded",
			body:           `{"receiver_id":"` + receiverID.String() + `","amount":10}`,
			idempotencyKey: "key-rl",
			withUser:       true,
			rateLimitAllow: false,
			wantStatus:     http.StatusTooManyRequests,
			wantErrMsg:     "rate limit exceeded",
		},
		{
			name:           "success",
			body:           `{"receiver_id":"` + receiverID.String() + `","amount":25,"description":"coffee"}`,
			idempotencyKey: "key-ok",
			withUser:       true,
			rateLimitAllow: true,
			wantStatus:     http.StatusAccepted,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mr, err := miniredis.Run()
			require.NoError(t, err)
			defer mr.Close()

			redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			defer func() { _ = redisClient.Close() }()

			senderID := uuid.New()
			svc := service.NewPaymentService(
				testutil.NewMockPaymentRepo(),
				testutil.NewMockIdempotencyRepo(),
				redisClient,
			)
			h := handler.NewPaymentHandler(svc, &mockRateLimiter{allow: tt.rateLimitAllow})

			req := httptest.NewRequest(http.MethodPost, "/api/v1/payments", bytes.NewBufferString(tt.body))
			req.Header.Set("Content-Type", "application/json")
			if tt.idempotencyKey != "" {
				req.Header.Set("X-Idempotency-Key", tt.idempotencyKey)
			}
			if tt.withUser {
				req = withUser(req, senderID)
			}

			rec := httptest.NewRecorder()
			h.CreatePayment(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)

			if tt.wantErrMsg != "" {
				var resp map[string]string
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
				assert.Contains(t, resp["error"], tt.wantErrMsg)
			}
		})
	}
}

func TestPaymentHandler_CreatePayment_DuplicateIdempotencyKey(t *testing.T) {
	receiverID := uuid.New()
	h, senderID := setupPaymentHandler(t)

	body := `{"receiver_id":"` + receiverID.String() + `","amount":42}`
	key := "duplicate-key"

	var firstID any
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/payments", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Idempotency-Key", key)
		req = withUser(req, senderID)

		rec := httptest.NewRecorder()
		h.CreatePayment(rec, req)
		require.Equal(t, http.StatusAccepted, rec.Code)

		var resp map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		if i == 0 {
			firstID = resp["id"]
		} else {
			assert.Equal(t, firstID, resp["id"])
			assert.Equal(t, float64(42), resp["amount"])
		}
	}
}
