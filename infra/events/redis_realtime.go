package events

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/redis/go-redis/v9"
)

// redisRealtimeBus implements RealtimeBus using Redis Pub/Sub.
// It supports pattern-based subscription (e.g., "ticker:*", "orders").
type redisRealtimeBus struct {
	client     *redis.Client
	channels   map[string]chan contract.RealtimeEnvelope // local cache of subscriber channels
	channelsMu sync.Mutex                                // protects channels map
	closeChan  chan struct{}                             // signaled when bus is closing
}

// NewRedisRealtimeBus creates a new Redis-backed realtime bus.
func NewRedisRealtimeBus(client *redis.Client) *redisRealtimeBus {
	bus := &redisRealtimeBus{
		client:    client,
		channels:  make(map[string]chan contract.RealtimeEnvelope),
		closeChan: make(chan struct{}),
	}
	go bus.processPubSub()
	return bus
}

// Subscribe listens for events on the given channel pattern.
// It returns a channel that receives RealtimeEnvelope events.
// The pattern can use "*" as a wildcard (e.g., "ticker:*").
func (b *redisRealtimeBus) Subscribe(ctx context.Context, channel string) <-chan contract.RealtimeEnvelope {
	b.channelsMu.Lock()
	ch, exists := b.channels[channel]
	if !exists {
		ch = make(chan contract.RealtimeEnvelope, 256) // buffered buffer
		b.channels[channel] = ch
		b.channelsMu.Unlock()

		// Subscribe to Redis Pub/Sub with pattern
		go b.subscribeToRedis(channel)
	} else {
		b.channelsMu.Unlock()
	}
	return ch
}

// Publish sends an event to all subscribers of the given channel.
func (b *redisRealtimeBus) Publish(ctx context.Context, channel string, envelope *contract.RealtimeEnvelope) error {
	pubSubChannel := "mogtrade:realtime:" + channel
	payload, err := envelopeToJSON(envelope)
	if err != nil {
		return err
	}
	return b.client.Publish(ctx, pubSubChannel, payload).Err()
}

// Close shuts down the bus, closing all subscriber channels.
func (b *redisRealtimeBus) Close() error {
	close(b.closeChan)
	b.channelsMu.Lock()
	for _, ch := range b.channels {
		close(ch)
	}
	b.channels = make(map[string]chan contract.RealtimeEnvelope)
	b.channelsMu.Unlock()
	return b.client.Close()
}

// processPubSub listens to Redis Pub/Sub messages and fan-outs to local subscribers.
func (b *redisRealtimeBus) processPubSub() {
	ctx := context.Background()
	ps := b.client.Subscribe(ctx, "mogtrade:realtime:*")
	defer ps.Close()

	for {
		select {
		case <-b.closeChan:
			return
		case msg := <-ps.Channel():
			// Channel name is "mogtrade:realtime:<channelname>"
			patternChannel := msg.Channel[len("mogtrade:realtime:"):]
			b.channelsMu.Lock()
			ch, exists := b.channels[patternChannel]
			if exists {
				// Parse the envelope from the message payload
				var envelope contract.RealtimeEnvelope
				if err := parseJSON([]byte(msg.Payload), &envelope); err == nil {
					select {
					case ch <- envelope:
					default:
						// Buffer full, could implement backpressure here
					}
				}
			}
			b.channelsMu.Unlock()
		}
	}
}

// subscribeToRedis subscribes to a specific Redis Pub/Sub channel pattern.
// This is called when a new subscriber registers.
func (b *redisRealtimeBus) subscribeToRedis(pattern string) {
	ctx := context.Background()
	ps := b.client.Subscribe(ctx, "mogtrade:realtime:"+pattern)
	defer ps.Close()

	for {
		select {
		case <-b.closeChan:
			return
		case msg := <-ps.Channel():
			channelName := msg.Channel[len("mogtrade:realtime:"):]
			b.channelsMu.Lock()
			ch, exists := b.channels[channelName]
			if exists {
				var envelope contract.RealtimeEnvelope
				if err := parseJSON([]byte(msg.Payload), &envelope); err == nil {
					select {
					case ch <- envelope:
					default:
						// Buffer full
					}
				}
			}
			b.channelsMu.Unlock()
		}
	}
}

// envelopeToJSON marshals a RealtimeEnvelope to JSON string.
func envelopeToJSON(envelope *contract.RealtimeEnvelope) (string, error) {
	data, err := json.Marshal(envelope)
	return string(data), err
}

// parseJSON unmarshals JSON bytes into a RealtimeEnvelope.
func parseJSON(data []byte, v any) error {
	return json.Unmarshal(data, v)
}