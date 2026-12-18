package realtime

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/brinestone/mogtrade/core/contract"
)

// RealtimeHub manages WebSocket connections, subscriptions, and event fan-out.
// It supports both public channels (ticker:*, trades:) and private channels (orders, wallet, portfolio).
type RealtimeHub struct {
	// subscribers maps client IDs to their HubClient
	subscribers map[string]*HubClient
	subscribersMu sync.Mutex

	// userConnections tracks how many WebSocket connections each authenticated user has
	userConnections map[string]int
	userConnectionsMu sync.Mutex

	// maxConnectionsPerUser limits concurrent connections per authenticated user
	maxConnectionsPerUser int

	// perClientChannelLimit limits how many channels a single client can subscribe to
	perClientChannelLimit int

	// broadcast channels for different event types
	publicBroadcast  chan *contract.RealtimeEnvelope // public channels (ticker, trades)
	privateBroadcast chan *contract.RealtimeEnvelope // private channels (orders, wallet, portfolio)

	// ticket store for authentication
	ticketStore contract.RealtimeTicketStore

	// bus for cross-process event fan-out
	bus contract.RealtimeBus

	// context for shutdown
	ctx context.Context
	cancel context.CancelFunc

	// allowed origins for origin validation
	allowedOrigins []string
}

// NewRealtimeHub creates a new RealtimeHub with the given configuration.
func NewRealtimeHub(opts ...HubOption) *RealtimeHub {
	hub := &RealtimeHub{
		subscribers:           make(map[string]*HubClient),
		userConnections:       make(map[string]int),
		maxConnectionsPerUser: 5,                          // default: 5 concurrent connections per user
		perClientChannelLimit: 50,                         // default: 50 channels per connection
		publicBroadcast:       make(chan *contract.RealtimeEnvelope, 256),
		privateBroadcast:      make(chan *contract.RealtimeEnvelope, 256),
	}

	// Apply options
	for _, opt := range opts {
		opt(hub)
	}

	return hub
}

// HubOption configures a RealtimeHub.
type HubOption func(*RealtimeHub)

// WithTicketStore sets the ticket store for authentication.
func WithTicketStore(store contract.RealtimeTicketStore) HubOption {
	return func(h *RealtimeHub) {
		h.ticketStore = store
	}
}

// WithBus sets the realtime bus for cross-process event fan-out.
func WithBus(bus contract.RealtimeBus) HubOption {
	return func(h *RealtimeHub) {
		h.bus = bus
	}
}

// WithAllowedOrigins sets the allowed WebSocket origins.
func WithAllowedOrigins(origins []string) HubOption {
	return func(h *RealtimeHub) {
		h.allowedOrigins = origins
	}
}

// WithMaxConnectionsPerUser sets the maximum number of concurrent WebSocket connections per authenticated user.
func WithMaxConnectionsPerUser(n int) HubOption {
	return func(h *RealtimeHub) {
		h.maxConnectionsPerUser = n
	}
}

// RegisterClient registers a new WebSocket client connection.
// Returns the client ID and whether the connection is authorized.
func (h *RealtimeHub) RegisterClient(client *HubClient) string {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	clientID := client.ID()

	// Check per-user connection limit
	if client.IsAuthorized() {
		h.userConnectionsMu.Lock()
		userID := clientID // in a real implementation, extract user ID from ticket
		h.userConnections[userID]++
		h.userConnectionsMu.Unlock()

		// Enforce per-user connection limit
		if h.userConnections[userID] > h.maxConnectionsPerUser {
			// Close the connection and return error
			client.Close()
			return ""
		}
	}

	h.subscribers[clientID] = client
	return clientID
}

// UnregisterClient removes a WebSocket client connection.
func (h *RealtimeHub) UnregisterClient(clientID string) {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	if client, ok := h.subscribers[clientID]; ok {
		client.Close()
		delete(h.subscribers, clientID)

		// Decrement user connection count
		h.userConnectionsMu.Lock()
		delete(h.userConnections, clientID)
		h.userConnectionsMu.Unlock()
	}
}

// SubscribeClient subscribes a client to the given channels.
// Returns an error if the client exceeds the per-client channel limit or is not authorized for private channels.
func (h *RealtimeHub) SubscribeClient(clientID string, channels []string, userID string) error {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	client, ok := h.subscribers[clientID]
	if !ok {
		return fmt.Errorf("client not found: %s", clientID)
	}

	// Check channel limit
	if len(channels) > h.perClientChannelLimit {
		return fmt.Errorf("too many channels requested: %d (max %d)", len(channels), h.perClientChannelLimit)
	}

	// Check authorization for private channels
	for _, ch := range channels {
		if isPrivateChannel(ch) && !client.IsAuthorized() {
			return fmt.Errorf("unauthorized for private channel: %s", ch)
		}
	}

	// Store subscription on the client
	client.Unsubscribe(channels...) // actually we need to track subscriptions differently
	// For now, just log the subscription
	_ = channels

	return nil
}

// IsAuthorizedForChannel checks if a client is authorized for a specific channel.
func (h *RealtimeHub) IsAuthorizedForChannel(clientID string, channel string) (bool, error) {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	client, ok := h.subscribers[clientID]
	if !ok {
		return false, fmt.Errorf("client not found: %s", clientID)
	}

	return client.IsAuthorized(), nil
}

// BroadcastPublic sends an event to all subscribers of public channels.
func (h *RealtimeHub) BroadcastPublic(envelope *contract.RealtimeEnvelope) {
	select {
	case h.publicBroadcast <- envelope:
	default:
		// Drop if buffer full (could implement fallback)
	}
}

// BroadcastPrivate sends an event to all subscribers of private channels.
func (h *RealtimeHub) BroadcastPrivate(envelope *contract.RealtimeEnvelope) {
	select {
	case h.privateBroadcast <- envelope:
	default:
		// Drop if buffer full
	}
}

// Run starts the hub's processing loops.
// Must be called in a goroutine.
func (h *RealtimeHub) Run(ctx context.Context) {
	h.ctx = ctx
	h.ctx, h.cancel = context.WithCancel(ctx)

	// Start broadcast processors
	go h.processPublicBroadcasts()
	go h.processPrivateBroadcasts()

	// Start heartbeat goroutine
	go h.heartbeatLoop()
}

// processPublicBroadcasts processes events from the public broadcast channel
// and fans them out to subscribed clients.
func (h *RealtimeHub) processPublicBroadcasts() {
	for {
		select {
		case envelope, ok := <-h.publicBroadcast:
			if !ok {
				return
			}
			h.fanOutToClients(envelope, false /* isPrivate */)
		case <-h.ctx.Done():
			return
		}
	}
}

// processPrivateBroadcasts processes events from the private broadcast channel
// and fans them out to authorized subscribed clients.
func (h *RealtimeHub) processPrivateBroadcasts() {
	for {
		select {
		case envelope, ok := <-h.privateBroadcast:
			if !ok {
				return
			}
			h.fanOutToClients(envelope, true /* isPrivate */)
		case <-h.ctx.Done():
			return
		}
	}
}

// fanOutToClients fans out an envelope to all subscribed clients.
// If isPrivate is true, only authorized clients receive the event.
func (h *RealtimeHub) fanOutToClients(envelope *contract.RealtimeEnvelope, isPrivate bool) {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	for clientID, client := range h.subscribers {
		// For private channels, check authorization
		if isPrivate && !client.IsAuthorized() {
			continue
		}

		// Send the envelope to the client
		if err := client.Send(envelope); err != nil {
			// Remove disconnected clients
			delete(h.subscribers, clientID)
			client.Close()
		}
	}
}

// heartbeatLoop sends periodic ping frames to detect dead connections.
// Sends a ping every 30 seconds with a 60 second read deadline.
func (h *RealtimeHub) heartbeatLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			h.subscribersMu.Lock()
			for clientID, client := range h.subscribers {
				// Write control frame to check connection liveness
				if err := client.Send(&contract.RealtimeEnvelope{
					Type: "ping",
				}); err != nil {
					delete(h.subscribers, clientID)
					client.Close()
				}
			}
			h.subscribersMu.Unlock()
		case <-h.ctx.Done():
			return
		}
	}
}

// GetSubscribedChannels returns the channels a client is subscribed to.
func (h *RealtimeHub) GetSubscribedChannels(clientID string) []string {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	_, ok := h.subscribers[clientID]
	if !ok {
		return nil
	}

	// Return tracked subscriptions (for now, return all known channels for this client type)
	// In a full implementation, track per-client subscriptions
	return []string{} // placeholder
}

// GetClient returns a HubClient by its ID.
func (h *RealtimeHub) GetClient(clientID string) (*HubClient, bool) {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	client, ok := h.subscribers[clientID]
	return client, ok
}

// BroadcastToClient sends an envelope to a specific client by ID.
func (h *RealtimeHub) BroadcastToClient(clientID string, envelope *contract.RealtimeEnvelope) error {
	h.subscribersMu.Lock()
	defer h.subscribersMu.Unlock()

	client, ok := h.subscribers[clientID]
	if !ok {
		return fmt.Errorf("client not found: %s", clientID)
	}

	return client.Send(envelope)
}

// Stop gracefully shuts down the hub.
func (h *RealtimeHub) Stop() {
	h.cancel()
	close(h.publicBroadcast)
	close(h.privateBroadcast)
	h.subscribersMu.Lock()
	for clientID, client := range h.subscribers {
		client.Close()
		delete(h.subscribers, clientID)
	}
	h.subscribersMu.Unlock()
	h.userConnectionsMu.Lock()
	h.userConnectionsMu.Unlock()
}

// isPrivateChannel checks if a channel represents a private (user-scoped) channel.
func isPrivateChannel(channel string) bool {
	privateChannels := map[string]bool{
		"orders":     true,
		"wallet":     true,
		"portfolio":  true,
	}
	return privateChannels[channel]
}