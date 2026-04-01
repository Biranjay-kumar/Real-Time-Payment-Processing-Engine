package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type idempotencyRepository struct {
	db *pgxpool.Pool
}

// NewIdempotencyRepository creates a SQL-backed IdempotencyRepository.
func NewIdempotencyRepository(db *pgxpool.Pool) IdempotencyRepository {
	return &idempotencyRepository{db: db}
}

func (r *idempotencyRepository) Store(ctx context.Context, key string, response []byte) error {
	query := `
		INSERT INTO idempotency_keys (key, response, created_at)
		VALUES ($1, $2::jsonb, NOW())
		ON CONFLICT (key) DO NOTHING
	`
	_, err := r.db.Exec(ctx, query, key, string(response))
	if err != nil {
		return fmt.Errorf("store idempotency key: %w", err)
	}
	return nil
}

func (r *idempotencyRepository) Get(ctx context.Context, key string) ([]byte, error) {
	query := `SELECT response FROM idempotency_keys WHERE key = $1`
	var response []byte
	err := r.db.QueryRow(ctx, query, key).Scan(&response)
	if err != nil {
		// pgx.ErrNoRows means key doesn't exist — return nil without error.
		return nil, nil
	}
	return response, nil
}
