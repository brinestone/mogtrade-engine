package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// redisCache implements contract.Cache using Redis.
type redisCache struct {
	client *redis.Client
}

func NewRedisCache(client *redis.Client) *redisCache {
	return &redisCache{client: client}
}

// Get retrieves the value stored at key.
func (c *redisCache) Get(ctx context.Context, key string) (string, error) {
	return c.client.Get(ctx, key).Result()
}

// Set stores value at key with the given TTL in seconds.
func (c *redisCache) Set(ctx context.Context, key string, value string, ttlSeconds int) error {
	return c.client.Set(ctx, key, value, time.Duration(ttlSeconds)*time.Second).Err()
}

// Delete removes the key from the cache.
func (c *redisCache) Delete(ctx context.Context, key string) error {
	return c.client.Del(ctx, key).Err()
}
