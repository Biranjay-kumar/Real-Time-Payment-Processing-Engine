package ratelimiter

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// RateLimiter defines the interface for rate limiting.
type RateLimiter interface {
	Allow(ctx context.Context, key string) (bool, error)
}

// slidingWindowLimiter uses Redis INCR + EXPIRE for a fixed-window counter.
// A stricter sliding window requires a sorted set; this gives a simple, low-overhead approach.
type slidingWindowLimiter struct {
	client *redis.Client
	limit  int           // max requests per window
	window time.Duration // window duration
}

// NewRedisRateLimiter creates a Redis-backed rate limiter.
// key pattern: "rl:<identifier>", e.g. "rl:<userID>" or "rl:<ip>".
func NewRedisRateLimiter(client *redis.Client, limit int, window time.Duration) RateLimiter {
	return &slidingWindowLimiter{
		client: client,
		limit:  limit,
		window: window,
	}
}

func (r *slidingWindowLimiter) Allow(ctx context.Context, key string) (bool, error) {
	redisKey := fmt.Sprintf("rl:%s", key)

	pipe := r.client.TxPipeline()
	incr := pipe.Incr(ctx, redisKey)
	pipe.Expire(ctx, redisKey, r.window)

	if _, err := pipe.Exec(ctx); err != nil {
		// Fail-open: allow the request if Redis is down.
		return true, fmt.Errorf("rate limiter redis error: %w", err)
	}

	count := incr.Val()
	return count <= int64(r.limit), nil
}
