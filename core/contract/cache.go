package contract

import (
	"context"
)

// Cache defines the interface for a key-value cache with TTL support.
// It decouples application-layer constructs from concrete cache implementations (e.g., Redis).
type Cache interface {
	// Get retrieves the value stored at key. Returns an error if the key does not exist.
	Get(ctx context.Context, key string) (string, error)
	// Set stores value at key with the given TTL in seconds.
	Set(ctx context.Context, key string, value string, ttlSeconds int) error
	// Delete removes the key from the cache.
	Delete(ctx context.Context, key string) error
}

// CacheBuilder helps construct Cache-backed caching logic.
type CacheBuilder struct {
	cache Cache
}

// NewCacheBuilder creates a new CacheBuilder.
func NewCacheBuilder(cache Cache) *CacheBuilder {
	return &CacheBuilder{cache: cache}
}

// GetOrSet retrieves the value at key from the cache.
// If the key does not exist, it calls the loader function, stores the result in the cache,
// and returns it. The result is serialized as a string.
func (b *CacheBuilder) GetOrSet(ctx context.Context, key string, ttlSeconds int, loader func() (string, error)) (string, error) {
	val, err := b.cache.Get(ctx, key)
	if err == nil {
		return val, nil
	}

	val, err = loader()
	if err != nil {
		return "", err
	}

	if setErr := b.cache.Set(ctx, key, val, ttlSeconds); setErr != nil {
		return val, nil
	}

	return val, nil
}
