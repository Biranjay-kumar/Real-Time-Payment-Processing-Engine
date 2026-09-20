package service_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/biranjay/payment-engine/internal/cache"
	"github.com/biranjay/payment-engine/internal/service"
	"github.com/biranjay/payment-engine/internal/testutil"
	"github.com/biranjay/payment-engine/internal/wallet"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newWalletService(t *testing.T, repo *testutil.MockWalletRepo) (*service.WalletService, *cache.TwoLayerCache) {
	t.Helper()

	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(func() {
		mr.Close()
	})

	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	l1, err := cache.NewLRUCache(128)
	require.NoError(t, err)
	l2 := cache.NewRedisCache(redisClient, time.Minute)
	twoLayer := cache.NewTwoLayerCache(l1, l2)

	return service.NewWalletService(repo, twoLayer), twoLayer
}

func TestWalletService_GetBalance(t *testing.T) {
	userID := uuid.New()
	walletID := uuid.New()

	tests := []struct {
		name    string
		setup   func(*testutil.MockWalletRepo, *cache.TwoLayerCache)
		wantErr string
		wantBal float64
	}{
		{
			name: "returns balance from database on cache miss",
			setup: func(repo *testutil.MockWalletRepo, _ *cache.TwoLayerCache) {
				repo.Wallets[userID] = &wallet.Wallet{
					ID: userID, UserID: userID, Balance: 150.75,
				}
			},
			wantBal: 150.75,
		},
		{
			name: "returns cached balance without hitting database again",
			setup: func(repo *testutil.MockWalletRepo, c *cache.TwoLayerCache) {
				repo.Wallets[userID] = &wallet.Wallet{
					ID: walletID, UserID: userID, Balance: 200,
				}
				data, _ := json.Marshal(repo.Wallets[userID])
				c.Get(context.Background(), "wallet:"+userID.String(), func(ctx context.Context, key string) ([]byte, error) {
					return data, nil
				})
				repo.Wallets[userID].Balance = 999 // mutate to prove cache is used
			},
			wantBal: 200,
		},
		{
			name: "wallet not found",
			setup: func(_ *testutil.MockWalletRepo, _ *cache.TwoLayerCache) {
			},
			wantErr: "wallet not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := testutil.NewMockWalletRepo()
			svc, twoLayer := newWalletService(t, repo)
			if tt.setup != nil {
				tt.setup(repo, twoLayer)
			}

			got, err := svc.GetBalance(context.Background(), userID)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.wantBal, got.Balance)
		})
	}
}

func TestWalletService_InvalidateCache(t *testing.T) {
	userID := uuid.New()
	repo := testutil.NewMockWalletRepo()
	repo.Wallets[userID] = &wallet.Wallet{ID: uuid.New(), UserID: userID, Balance: 100}

	svc, _ := newWalletService(t, repo)

	first, err := svc.GetBalance(context.Background(), userID)
	require.NoError(t, err)
	assert.Equal(t, 100.0, first.Balance)

	repo.Wallets[userID].Balance = 250
	second, err := svc.GetBalance(context.Background(), userID)
	require.NoError(t, err)
	assert.Equal(t, 100.0, second.Balance, "should still serve cached value")

	svc.InvalidateCache(context.Background(), userID)
	third, err := svc.GetBalance(context.Background(), userID)
	require.NoError(t, err)
	assert.Equal(t, 250.0, third.Balance)
}

func TestConcurrentWalletTransfers(t *testing.T) {
	senderID := uuid.New()
	receiverID := uuid.New()

	store := testutil.NewMemoryWalletStore(nil)
	store.SetBalance(senderID, 1000)
	store.SetBalance(receiverID, 0)

	const (
		goroutines = 50
		amount     = 10.0
	)

	var wg sync.WaitGroup
	errs := make(chan error, goroutines)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Transfer(context.Background(), senderID, receiverID, amount); err != nil {
				errs <- err
			}
		}()
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		assert.Contains(t, err.Error(), "insufficient funds")
	}

	assert.Equal(t, 500.0, store.Balance(senderID))
	assert.Equal(t, 500.0, store.Balance(receiverID))
	assert.Equal(t, 1000.0, store.Balance(senderID)+store.Balance(receiverID))
}

func TestConcurrentWalletTransfers_InsufficientBalance(t *testing.T) {
	senderID := uuid.New()
	receiverID := uuid.New()

	store := testutil.NewMemoryWalletStore(nil)
	store.SetBalance(senderID, 30)
	store.SetBalance(receiverID, 0)

	err := store.Transfer(context.Background(), senderID, receiverID, 50)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "insufficient funds")
	assert.Equal(t, 30.0, store.Balance(senderID))
}
