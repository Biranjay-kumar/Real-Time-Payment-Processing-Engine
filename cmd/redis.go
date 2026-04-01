package main

import (
	"context"

	pkgredis "github.com/biranjay/payment-engine/pkg/redis"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// SetupRedis initializes and returns a Redis client
func SetupRedis(ctx context.Context, cfg RedisConfig, log *zap.Logger) (*redis.Client, error) {
	redisCfg := pkgredis.Config{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	}

	client, err := pkgredis.NewClient(ctx, redisCfg)
	if err != nil {
		return nil, err
	}

	log.Info("redis connected")
	return client, nil
}
