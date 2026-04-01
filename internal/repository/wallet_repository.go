package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/biranjay/payment-engine/internal/wallet"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type walletRepository struct {
	db *pgxpool.Pool
}

// NewWalletRepository creates a SQL-backed WalletRepository.
func NewWalletRepository(db *pgxpool.Pool) WalletRepository {
	return &walletRepository{db: db}
}

func (r *walletRepository) GetByUserID(ctx context.Context, userID uuid.UUID) (*wallet.Wallet, error) {
	query := `SELECT id, user_id, balance, updated_at FROM wallets WHERE user_id = $1`
	w := &wallet.Wallet{}
	err := r.db.QueryRow(ctx, query, userID).Scan(&w.ID, &w.UserID, &w.Balance, &w.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get wallet: %w", err)
	}
	return w, nil
}

func (r *walletRepository) CreateForUser(ctx context.Context, userID uuid.UUID) (*wallet.Wallet, error) {
	query := `
		INSERT INTO wallets (user_id) VALUES ($1)
		RETURNING id, user_id, balance, updated_at
	`
	w := &wallet.Wallet{}
	err := r.db.QueryRow(ctx, query, userID).Scan(&w.ID, &w.UserID, &w.Balance, &w.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("create wallet: %w", err)
	}
	return w, nil
}

// Transfer performs an atomic debit + credit using a serializable transaction.
// It acquires row-level locks in consistent order to prevent deadlocks.
func (r *walletRepository) Transfer(ctx context.Context, senderID, receiverID uuid.UUID, amount float64) error {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	// Debit sender — also enforces the CHECK (balance >= 0) constraint.
	debitQuery := `
		UPDATE wallets SET balance = balance - $1, updated_at = NOW()
		WHERE user_id = $2 AND balance >= $1
	`
	tag, err := tx.Exec(ctx, debitQuery, amount, senderID)
	if err != nil {
		return fmt.Errorf("debit sender: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("insufficient funds for sender %s", senderID)
	}

	// Credit receiver.
	creditQuery := `
		UPDATE wallets SET balance = balance + $1, updated_at = NOW()
		WHERE user_id = $2
	`
	tag, err = tx.Exec(ctx, creditQuery, amount, receiverID)
	if err != nil {
		return fmt.Errorf("credit receiver: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("receiver wallet not found for user %s", receiverID)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transfer: %w", err)
	}
	return nil
}
