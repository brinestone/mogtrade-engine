package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/coder/websocket"
)

// HubClient represents a connected WebSocket client.
type HubClient struct {
	// Unique client ID
	id string
	// WebSocket connection
	conn *websocket.Conn
	// Outbound message channel
	outbound chan *contract.RealtimeEnvelope
	// Subscriptions this client is subscribed to
	subscriptions map[string]bool
	// Authorization state
	authorized bool
	// User ID (set when authenticated via ticket)
	userID string
	// Context for this client's lifecycle
	ctx context.Context
	cancel context.CancelFunc
	// Mutex for thread-safe operations
	mu sync.Mutex
	// Hub reference for callbacks
	hub *RealtimeHub
	// isClosed tracks if the client has been closed
	isClosed bool
}

// NewHubClient creates a new HubClient for the given WebSocket connection.
func NewHubClient(conn *websocket.Conn, ctx context.Context, hub *RealtimeHub) *HubClient {
	clientCtx, cancel := context.WithCancel(ctx)
	client := &HubClient{
		id:            generateClientID(),
		conn:          conn,
		outbound:      make(chan *contract.RealtimeEnvelope, 128),
		subscriptions: make(map[string]bool),
		ctx:           clientCtx,
		cancel:        cancel,
		hub:           hub,
	}

	// Start the outbound writer goroutine
	go client.writeLoop()

	return client
}

// ID returns the client's unique identifier.
func (c *HubClient) ID() string {
	return c.id
}

// IsAuthorized returns whether the client has valid authentication.
func (c *HubClient) IsAuthorized() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.authorized
}

// SetAuthorized sets the authorization state and user ID.
func (c *HubClient) SetAuthorized(userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.authorized = true
	c.userID = userID
}

// Send writes an envelope to the client's outbound channel.
// Returns error if the channel is full or client is closed.
func (c *HubClient) Send(envelope *contract.RealtimeEnvelope) error {
	c.mu.Lock()
	if c.isClosed {
		c.mu.Unlock()
		return fmt.Errorf("client is closed")
	}
	c.mu.Unlock()

	select {
	case c.outbound <- envelope:
		return nil
	case <-c.ctx.Done():
		return fmt.Errorf("client context cancelled")
	default:
		// Buffer full - trigger backpressure disconnect
		return fmt.Errorf("outbound buffer full")
	}
}

// Subscribe adds a channel to this client's subscriptions.
func (c *HubClient) Subscribe(channel string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.isClosed {
		return fmt.Errorf("client is closed")
	}

	// Check per-client channel limit
	if len(c.subscriptions) >= c.hub.perClientChannelLimit {
		return fmt.Errorf("channel limit exceeded: %d (max %d)", len(c.subscriptions), c.hub.perClientChannelLimit)
	}

	// Check authorization for private channels
	if isPrivateChannel(channel) && !c.authorized {
		return fmt.Errorf("unauthorized for private channel: %s", channel)
	}

	c.subscriptions[channel] = true
	return nil
}

// SubscribeMultiple adds multiple channels to this client's subscriptions.
func (c *HubClient) SubscribeMultiple(channels []string) error {
	for _, ch := range channels {
		if err := c.Subscribe(ch); err != nil {
			return err
		}
	}
	return nil
}

// Unsubscribe removes channels from this client's subscriptions.
func (c *HubClient) Unsubscribe(channels ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, ch := range channels {
		delete(c.subscriptions, ch)
	}
	return nil
}

// GetSubscriptions returns the list of channels this client is subscribed to.
func (c *HubClient) GetSubscriptions() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	channels := make([]string, 0, len(c.subscriptions))
	for ch := range c.subscriptions {
		channels = append(channels, ch)
	}
	return channels
}

// IsSubscribed checks if the client is subscribed to a channel.
func (c *HubClient) IsSubscribed(channel string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.subscriptions[channel]
	return ok
}

// writeLoop continuously writes messages from the outbound channel to the WebSocket connection.
func (c *HubClient) writeLoop() {
	for {
		select {
		case envelope, ok := <-c.outbound:
			if !ok {
				// Channel closed
				return
			}

			// Use context with timeout for write deadline
			writeCtx, cancel := context.WithTimeout(c.ctx, 10*time.Second)

			// Marshal envelope to JSON
			data, err := json.Marshal(envelope)
			if err != nil {
				cancel()
				// Log error but continue
				continue
			}

			// Write as text message
			if err := c.conn.Write(writeCtx, websocket.MessageText, data); err != nil {
				cancel()
				// Connection error - close client
				c.Close()
				return
			}

			cancel()

		case <-c.ctx.Done():
			// Context cancelled
			return
		}
	}
}

// Close closes the client connection and cleans up resources.
func (c *HubClient) Close() error {
	c.mu.Lock()
	if c.isClosed {
		c.mu.Unlock()
		return nil
	}
	c.isClosed = true
	c.mu.Unlock()

	// Cancel context to stop write loop
	c.cancel()

	// Close the outbound channel
	close(c.outbound)

	// Close WebSocket connection
	return c.conn.Close(websocket.StatusNormalClosure, "client closed")
}

// ReadLoop reads incoming WebSocket messages and handles them.
// This should be called in a goroutine per client.
func (c *HubClient) ReadLoop() {
	for {
		// Use context with timeout for read deadline
		readCtx, cancel := context.WithTimeout(c.ctx, 60*time.Second)

		// Read message
		msgType, data, err := c.conn.Read(readCtx)
		cancel()

		if err != nil {
			// Connection closed or error
			c.Close()
			return
		}

		// Only handle text messages
		if msgType != websocket.MessageText {
			continue
		}

		// Parse the incoming message
		var msg map[string]any
		if err := json.Unmarshal(data, &msg); err != nil {
			// Send error response
			c.Send(&contract.RealtimeEnvelope{
				Type: "error",
				Data: map[string]string{"message": "invalid JSON"},
			})
			continue
		}

		// Handle the message
		c.handleMessage(msg)
	}
}

// handleMessage processes an incoming client message.
func (c *HubClient) handleMessage(msg map[string]any) {
	op, ok := msg["op"].(string)
	if !ok {
		c.Send(&contract.RealtimeEnvelope{
			Type: "error",
			Data: map[string]string{"message": "missing or invalid 'op' field"},
		})
		return
	}

	requestID, _ := msg["id"].(string)

	switch op {
	case "subscribe":
		channelsRaw, ok := msg["channels"].([]any)
		if !ok {
			c.Send(&contract.RealtimeEnvelope{
				Type: "error",
				ID:   requestID,
				Data: map[string]string{"message": "missing or invalid 'channels' field"},
			})
			return
		}

		var channels []string
		for _, ch := range channelsRaw {
			if chStr, ok := ch.(string); ok {
				channels = append(channels, chStr)
			}
		}

		if err := c.SubscribeMultiple(channels); err != nil {
			c.Send(&contract.RealtimeEnvelope{
				Type: "error",
				ID:   requestID,
				Data: map[string]string{"message": err.Error()},
			})
			return
		}

		c.Send(&contract.RealtimeEnvelope{
			Type:     "subscribed",
			ID:       requestID,
			Channel:  "", // could list channels
			Data:     map[string]any{"channels": channels},
		})

	case "unsubscribe":
		channelsRaw, ok := msg["channels"].([]any)
		if !ok {
			c.Send(&contract.RealtimeEnvelope{
				Type: "error",
				ID:   requestID,
				Data: map[string]string{"message": "missing or invalid 'channels' field"},
			})
			return
		}

		var channels []string
		for _, ch := range channelsRaw {
			if chStr, ok := ch.(string); ok {
				channels = append(channels, chStr)
			}
		}

		c.Unsubscribe(channels...)

		c.Send(&contract.RealtimeEnvelope{
			Type:    "unsubscribed",
			ID:      requestID,
			Data:    map[string]any{"channels": channels},
		})

	case "ping":
		c.Send(&contract.RealtimeEnvelope{
			Type: "pong",
			ID:   requestID,
		})

	default:
		c.Send(&contract.RealtimeEnvelope{
			Type: "error",
			ID:   requestID,
			Data: map[string]string{"message": fmt.Sprintf("unknown operation: %s", op)},
		})
	}
}

// generateClientID generates a unique client ID.
func generateClientID() string {
	return fmt.Sprintf("ws-%d", time.Now().UnixNano())
}