package contract

import (
	"context"
)

// RealtimeEnvelope represents a realtime event sent to WebSocket clients.
type RealtimeEnvelope struct {
	// Type of message: "event", "subscribed", "unsubscribed", "pong", "error"
	Type string `json:"type"`
	// Channel the event belongs to (e.g., "ticker:BTC-USD", "orders")
	Channel string `json:"channel,omitempty"`
	// Event name (e.g., "order.matched", "ticker.updated")
	Event string `json:"event,omitempty"`
	// Timestamp in RFC3339 format
	Timestamp string `json:"ts"`
	// Payload data
	Data any `json:"data,omitempty"`
	// Request ID for correlating requests
	ID string `json:"id,omitempty"`
}

// RealtimeBus defines the interface for publishing/subcribing to realtime events.
// It decouples event producers from WebSocket consumers using Redis Pub/Sub.
type RealtimeBus interface {
	// Subscribe listens for events on the given channel pattern.
	// Returns a channel that receives RealtimeEnvelope events.
	Subscribe(ctx context.Context, channel string) <-chan RealtimeEnvelope
	// Publish sends an event to all subscribers of the given channel.
	Publish(ctx context.Context, channel string, envelope *RealtimeEnvelope) error
	// Close shuts down the bus.
	Close() error
}

// RealtimeTicketStore defines the interface for managing authentication tickets.
// Tickets are short-lived (e.g., 30s TTL) and allow atomic consumption.
type RealtimeTicketStore interface {
	// SetTicket sets a ticket with a user ID and TTL.
	SetTicket(ctx context.Context, ticket string, userID string, ttlSeconds int) error
	// GetDel atomically gets and deletes a ticket.
	GetDel(ctx context.Context, ticket string) (string, error)
	// TicketExists checks if a ticket exists without consuming it.
	TicketExists(ctx context.Context, ticket string) (bool, error)
}

// RealtimeEnvelopeBuilder helps construct RealtimeEnvelope instances.
type RealtimeEnvelopeBuilder struct {
	envelope *RealtimeEnvelope
}

// NewRealtimeEnvelope creates a new builder.
func NewRealtimeEnvelope() *RealtimeEnvelopeBuilder {
	return &RealtimeEnvelopeBuilder{
		envelope: &RealtimeEnvelope{},
	}
}

// WithType sets the message type.
func (b *RealtimeEnvelopeBuilder) WithType(t string) *RealtimeEnvelopeBuilder {
	b.envelope.Type = t
	return b
}

// WithChannel sets the channel name.
func (b *RealtimeEnvelopeBuilder) WithChannel(c string) *RealtimeEnvelopeBuilder {
	b.envelope.Channel = c
	return b
}

// WithEvent sets the event name.
func (b *RealtimeEnvelopeBuilder) WithEvent(e string) *RealtimeEnvelopeBuilder {
	b.envelope.Event = e
	return b
}

// WithTimestamp sets the timestamp.
func (b *RealtimeEnvelopeBuilder) WithTimestamp(ts string) *RealtimeEnvelopeBuilder {
	b.envelope.Timestamp = ts
	return b
}

// WithData sets the payload data.
func (b *RealtimeEnvelopeBuilder) WithData(d any) *RealtimeEnvelopeBuilder {
	b.envelope.Data = d
	return b
}

// WithID sets the request ID.
func (b *RealtimeEnvelopeBuilder) WithID(id string) *RealtimeEnvelopeBuilder {
	b.envelope.ID = id
	return b
}

// Build produces the RealtimeEnvelope.
func (b *RealtimeEnvelopeBuilder) Build() *RealtimeEnvelope {
	return b.envelope
}

// RealtimeClient defines the interface for a connected WebSocket client.
type RealtimeClient interface {
	// Send sends an envelope to this client.
	Send(*RealtimeEnvelope) error
	// Close closes the client connection.
	Close() error
	// ID returns the client's unique identifier.
	ID() string
}

// HubClient is the internal representation of a connected WebSocket client.
type HubClient interface {
	// Send writes an envelope to the client's outbound channel.
	Send(event *RealtimeEnvelope) error
	// ID returns the client's unique identifier.
	ID() string
	// Unsubscribe removes the client from the given channels.
	Unsubscribe(channels ...string) error
	// IsAuthorized returns whether the client has valid authentication.
	IsAuthorized() bool
}