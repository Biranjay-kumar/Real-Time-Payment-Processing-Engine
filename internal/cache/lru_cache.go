package cache

import (
	lru "github.com/hashicorp/golang-lru/v2"
)

// LRUCache is an in-memory Least-Recently-Used cache (Layer 1).
type LRUCache struct {
	cache *lru.Cache[string, []byte]
}

// NewLRUCache creates an LRU cache with the given capacity.
func NewLRUCache(capacity int) (*LRUCache, error) {
	c, err := lru.New[string, []byte](capacity)
	if err != nil {
		return nil, err
	}
	return &LRUCache{cache: c}, nil
}

func (c *LRUCache) Get(key string) ([]byte, bool) {
	val, ok := c.cache.Get(key)
	return val, ok
}

func (c *LRUCache) Set(key string, value []byte) {
	c.cache.Add(key, value)
}

func (c *LRUCache) Delete(key string) {
	c.cache.Remove(key)
}
