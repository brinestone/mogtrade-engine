package events

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// redisTicketStore implements RealtimeTicketStore using Redis.
// Tickets are stored as Redis keys with a TTL (e.g., 30 seconds).
// GetDel atomically GETs and DEL the key.
type redisTicketStore struct {
	client *redis.Client
}

func NewRedisTicketStore(client *redis.Client) *redisTicketStore {
	return &redisTicketStore{client: client}
}

// SetTicket sets a ticket with a user ID and TTL.
func (s *redisTicketStore) SetTicket(ctx context.Context, ticket string, userID string, ttlSeconds int) error {
	key := "realtime:ticket:" + ticket
	return s.client.Set(ctx, key, userID, time.Duration(ttlSeconds)*time.Second).Err()
}

// GetDel atomically gets and deletes a ticket key.
// Returns the user ID if found, or empty string if not found/expired.
func (s *redisTicketStore) GetDel(ctx context.Context, ticket string) (string, error) {
	key := "realtime:ticket:" + ticket
	// Use GETDEL which atomically gets and deletes the key
	result, err := s.client.GetDel(ctx, key).Result()
	if err != nil {
		return "", err
	}
	return result, nil
}

// TicketExists checks if a ticket exists without consuming it.
func (s *redisTicketStore) TicketExists(ctx context.Context, ticket string) (bool, error) {
	key := "realtime:ticket:" + ticket
	_, err := s.client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return true, nil
}