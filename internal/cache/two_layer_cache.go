package cache

import (
	"context"
)

// LoaderFunc fetches data from the source of truth (e.g. database) when both cache layers miss.
type LoaderFunc func(ctx context.Context, key string) ([]byte, error)

// TwoLayerCache coordinates an L1 in-memory LRU cache and an L2 Redis cache.
// Read path: L1 hit → return | L1 miss → L2 hit → populate L1 → return | L2 miss → loader → populate both → return.
type TwoLayerCache struct {
	l1 *LRUCache
	l2 *RedisCache
}

// NewTwoLayerCache builds a cache that checks L1, then L2, then calls the loader.
func NewTwoLayerCache(l1 *LRUCache, l2 *RedisCache) *TwoLayerCache {
	return &TwoLayerCache{l1: l1, l2: l2}
}

// Get retrieves a value, populating caches on miss.
func (c *TwoLayerCache) Get(ctx context.Context, key string, loader LoaderFunc) ([]byte, error) {
	// L1 check.
	if val, ok := c.l1.Get(key); ok {
		return val, nil
	}

	// L2 check.
	if val, ok := c.l2.Get(ctx, key); ok {
		c.l1.Set(key, val) // back-fill L1
		return val, nil
	}

	// Database / source-of-truth load.
	val, err := loader(ctx, key)
	if err != nil {
		return nil, err
	}
	if val == nil {
		return nil, nil
	}

	// Populate both layers.
	_ = c.l2.Set(ctx, key, val)
	c.l1.Set(key, val)
	return val, nil
}

// Invalidate removes the key from both cache layers (call on write/update).
func (c *TwoLayerCache) Invalidate(ctx context.Context, key string) {
	c.l1.Delete(key)
	_ = c.l2.Delete(ctx, key)
}
