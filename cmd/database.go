package main

import (
	"context"

	"github.com/biranjay/payment-engine/pkg/database"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// SetupDatabase initializes and returns a database connection
func SetupDatabase(ctx context.Context, cfg DatabaseConfig, log *zap.Logger) (*pgxpool.Pool, error) {
	dbCfg := database.Config{
		URL: cfg.URL,
	}

	db, err := database.Connect(ctx, dbCfg)
	if err != nil {
		return nil, err
	}

	log.Info("postgres connected")
	return db, nil
}
