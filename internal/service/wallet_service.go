package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/biranjay/payment-engine/internal/cache"
	"github.com/biranjay/payment-engine/internal/repository"
	"github.com/biranjay/payment-engine/internal/wallet"
	"github.com/google/uuid"
)

// WalletService handles wallet balance reads with two-layer caching.
type WalletService struct {
	walletRepo repository.WalletRepository
	cache      *cache.TwoLayerCache
}

// NewWalletService creates a WalletService.
func NewWalletService(walletRepo repository.WalletRepository, cache *cache.TwoLayerCache) *WalletService {
	return &WalletService{walletRepo: walletRepo, cache: cache}
}

// GetBalance returns the wallet for a user, using L1→L2→DB fallback.
func (s *WalletService) GetBalance(ctx context.Context, userID uuid.UUID) (*wallet.Wallet, error) {
	cacheKey := fmt.Sprintf("wallet:%s", userID)

	data, err := s.cache.Get(ctx, cacheKey, func(ctx context.Context, key string) ([]byte, error) {
		w, err := s.walletRepo.GetByUserID(ctx, userID)
		if err != nil {
			return nil, err
		}
		if w == nil {
			return nil, nil
		}
		return json.Marshal(w)
	})
	if err != nil {
		return nil, fmt.Errorf("get balance: %w", err)
	}
	if data == nil {
		return nil, fmt.Errorf("wallet not found for user %s", userID)
	}

	var w wallet.Wallet
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("unmarshal wallet: %w", err)
	}
	return &w, nil
}

// InvalidateCache removes wallet from both cache layers (call after a transfer).
func (s *WalletService) InvalidateCache(ctx context.Context, userID uuid.UUID) {
	s.cache.Invalidate(ctx, fmt.Sprintf("wallet:%s", userID))
}
