package testutil

import (
	"context"
	"fmt"
	"sync"

	"github.com/biranjay/payment-engine/internal/payment"
	"github.com/biranjay/payment-engine/internal/wallet"
	"github.com/biranjay/payment-engine/internal/webhook"
	"github.com/google/uuid"
)

// MockPaymentRepo is an in-memory PaymentRepository for unit tests.
type MockPaymentRepo struct {
	mu       sync.Mutex
	Payments map[uuid.UUID]*payment.Payment
	CreateFn func(ctx context.Context, p *payment.Payment) error
}

func NewMockPaymentRepo() *MockPaymentRepo {
	return &MockPaymentRepo{Payments: make(map[uuid.UUID]*payment.Payment)}
}

func (m *MockPaymentRepo) Create(ctx context.Context, p *payment.Payment) error {
	if m.CreateFn != nil {
		return m.CreateFn(ctx, p)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Payments[p.ID] = p
	return nil
}

func (m *MockPaymentRepo) GetByID(ctx context.Context, id uuid.UUID) (*payment.Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.Payments[id]
	if !ok {
		return nil, nil
	}
	return p, nil
}

func (m *MockPaymentRepo) GetByIdempotencyKey(ctx context.Context, key string) (*payment.Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.Payments {
		if p.IdempotencyKey == key {
			return p, nil
		}
	}
	return nil, nil
}

func (m *MockPaymentRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status payment.Status) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.Payments[id]
	if !ok {
		return fmt.Errorf("payment not found")
	}
	p.Status = status
	return nil
}

// MockIdempotencyRepo is an in-memory IdempotencyRepository for unit tests.
type MockIdempotencyRepo struct {
	mu   sync.Mutex
	Keys map[string][]byte
}

func NewMockIdempotencyRepo() *MockIdempotencyRepo {
	return &MockIdempotencyRepo{Keys: make(map[string][]byte)}
}

func (m *MockIdempotencyRepo) Store(ctx context.Context, key string, response []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.Keys[key]; exists {
		return nil
	}
	m.Keys[key] = response
	return nil
}

func (m *MockIdempotencyRepo) Get(ctx context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	val, ok := m.Keys[key]
	if !ok {
		return nil, nil
	}
	return val, nil
}

// MockWalletRepo is a configurable in-memory WalletRepository.
type MockWalletRepo struct {
	mu        sync.Mutex
	Wallets   map[uuid.UUID]*wallet.Wallet
	TransferFn func(ctx context.Context, senderID, receiverID uuid.UUID, amount float64) error
}

func NewMockWalletRepo() *MockWalletRepo {
	return &MockWalletRepo{Wallets: make(map[uuid.UUID]*wallet.Wallet)}
}

func (m *MockWalletRepo) GetByUserID(ctx context.Context, userID uuid.UUID) (*wallet.Wallet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.Wallets[userID]
	if !ok {
		return nil, nil
	}
	return w, nil
}

func (m *MockWalletRepo) CreateForUser(ctx context.Context, userID uuid.UUID) (*wallet.Wallet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := &wallet.Wallet{ID: uuid.New(), UserID: userID, Balance: 0}
	m.Wallets[userID] = w
	return w, nil
}

func (m *MockWalletRepo) Transfer(ctx context.Context, senderID, receiverID uuid.UUID, amount float64) error {
	if m.TransferFn != nil {
		return m.TransferFn(ctx, senderID, receiverID, amount)
	}
	return NewMemoryWalletStore(m.Wallets).Transfer(ctx, senderID, receiverID, amount)
}

// MemoryWalletStore implements atomic wallet transfers for concurrency tests.
type MemoryWalletStore struct {
	mu       sync.Mutex
	balances map[uuid.UUID]float64
}

func NewMemoryWalletStore(existing map[uuid.UUID]*wallet.Wallet) *MemoryWalletStore {
	balances := make(map[uuid.UUID]float64)
	for userID, w := range existing {
		balances[userID] = w.Balance
	}
	return &MemoryWalletStore{balances: balances}
}

func (s *MemoryWalletStore) SetBalance(userID uuid.UUID, balance float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balances[userID] = balance
}

func (s *MemoryWalletStore) Balance(userID uuid.UUID) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.balances[userID]
}

func (s *MemoryWalletStore) Transfer(ctx context.Context, senderID, receiverID uuid.UUID, amount float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	senderBal, ok := s.balances[senderID]
	if !ok || senderBal < amount {
		return fmt.Errorf("insufficient funds for sender %s", senderID)
	}
	if _, ok := s.balances[receiverID]; !ok {
		return fmt.Errorf("receiver wallet not found for user %s", receiverID)
	}

	s.balances[senderID] = senderBal - amount
	s.balances[receiverID] += amount
	return nil
}

// MockWebhookStore satisfies webhookStore for worker tests.
type MockWebhookStore struct{}

func (m *MockWebhookStore) GetActiveByUserID(ctx context.Context, userID uuid.UUID) ([]*webhook.Webhook, error) {
	return nil, nil
}

func (m *MockWebhookStore) CreateDelivery(ctx context.Context, d *webhook.WebhookDelivery) error {
	return nil
}

func (m *MockWebhookStore) UpdateDelivery(ctx context.Context, d *webhook.WebhookDelivery) error {
	return nil
}
