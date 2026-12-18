package controller

import (
	"log/slog"
	"net/http"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/brinestone/mogtrade/web/middleware"
	"github.com/brinestone/mogtrade/web/realtime"
	"github.com/gin-gonic/gin"
	"github.com/coder/websocket"
	"github.com/oklog/ulid/v2"
)

// Realtime controller handles WebSocket realtime connections.
// Mounted at /realtime (unversioned, outside /v1).
type Realtime struct {
	logger         *slog.Logger
	hub            *realtime.RealtimeHub
	ticketStore    contract.RealtimeTicketStore
	bus            contract.RealtimeBus
	allowedOrigins []string
}

// NewRealtimeController creates a new Realtime controller.
func NewRealtimeController(
	logger *slog.Logger,
	hub *realtime.RealtimeHub,
	ticketStore contract.RealtimeTicketStore,
	bus contract.RealtimeBus,
	allowedOrigins []string,
) *Realtime {
	return &Realtime{
		logger:         logger.With("controller", "realtime"),
		hub:            hub,
		ticketStore:    ticketStore,
		bus:            bus,
		allowedOrigins: allowedOrigins,
	}
}

// handleGetTicket handles POST /realtime/ticket
// Issues a short-lived authentication ticket for WebSocket connections.
// Requires JWT authentication.
func (c *Realtime) handleGetTicket(ctx *gin.Context) {
	userID := helpers.GetCurrentUserId(ctx)
	if userID == "" {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	// Generate a secure random ticket (ULID)
	ticket, err := generateSecureTicket()
	if err != nil {
		c.logger.Error("failed to generate ticket", "error", err)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate ticket"})
		return
	}

	// Store ticket in Redis with 30 second TTL
	ttlSeconds := 30
	if err := c.ticketStore.SetTicket(ctx.Request.Context(), ticket, userID, ttlSeconds); err != nil {
		c.logger.Error("failed to store ticket", "error", err)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to store ticket"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"ticket":      ticket,
		"expires_in":  ttlSeconds,
	})
}

// handleWebSocket handles GET /realtime/ws
// Upgrades HTTP connection to WebSocket and manages the client lifecycle.
// Accepts optional ?ticket= query parameter for authenticated connections.
func (c *Realtime) handleWebSocket(ctx *gin.Context) {
	// Check origin
	origin := ctx.GetHeader("Origin")
	if !c.isOriginAllowed(origin) {
		c.logger.Warn("websocket connection rejected: origin not allowed", "origin", origin)
		ctx.AbortWithStatus(http.StatusForbidden)
		return
	}

	// Check for optional ticket
	ticket := ctx.Query("ticket")
	var userID string

	if ticket != "" {
		// Consume ticket atomically
		consumedUserID, err := c.ticketStore.GetDel(ctx.Request.Context(), ticket)
		if err != nil || consumedUserID == "" {
			c.logger.Warn("websocket connection rejected: invalid or expired ticket")
			ctx.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		userID = consumedUserID
	}

	// Upgrade to WebSocket
	wsConn, err := websocket.Accept(ctx.Writer, ctx.Request, &websocket.AcceptOptions{
		InsecureSkipVerify: false,
		OriginPatterns:     c.allowedOrigins,
	})
	if err != nil {
		c.logger.Error("failed to upgrade websocket", "error", err)
		return
	}

	// Create hub client
	client := realtime.NewHubClient(wsConn, ctx.Request.Context(), c.hub)

	// If authenticated via ticket, mark client as authorized
	if userID != "" {
		client.SetAuthorized(userID)
	}

	// Register client with hub
	clientID := c.hub.RegisterClient(client)
	if clientID == "" {
		// Connection limit exceeded or other error
		wsConn.Close(websocket.StatusPolicyViolation, "connection limit exceeded")
		return
	}

	c.logger.Info("websocket client connected", "client_id", clientID, "authorized", userID != "", "user_id", userID)

	// Start read loop in background
	go client.ReadLoop()

	// Wait for client context to be cancelled (client disconnects)
	<-ctx.Request.Context().Done()

	// Cleanup
	c.hub.UnregisterClient(clientID)
	c.logger.Info("websocket client disconnected", "client_id", clientID)
}

// isOriginAllowed checks if the origin is in the allowed list.
func (c *Realtime) isOriginAllowed(origin string) bool {
	if origin == "" {
		return false // No origin header - reject for security
	}

	for _, allowed := range c.allowedOrigins {
		if allowed == "*" || allowed == origin {
			return true
		}
		// Support wildcard subdomains like *.example.com
		if len(allowed) > 2 && allowed[0] == '*' && allowed[1] == '.' {
			domain := allowed[2:]
			if len(origin) > len(domain) && origin[len(origin)-len(domain):] == domain {
				return true
			}
		}
	}
	return false
}

// MountV1 is not used for realtime - it's mounted at root level.
// Keep this for interface compatibility.
func (c *Realtime) MountV1(r *gin.RouterGroup) {
	// Not used - realtime is mounted at root
}

// MountAtRoot mounts the realtime routes at the root router (not under /v1).
func (c *Realtime) MountAtRoot(r *gin.Engine) {
	// Public WebSocket endpoint (with optional ticket auth)
	r.GET("/realtime/ws", c.handleWebSocket)

	// Protected ticket endpoint (requires JWT)
	ticketGroup := r.Group("/realtime")
	ticketGroup.Use(middleware.ProvideJWTMiddleware()())
	ticketGroup.POST("/ticket", c.handleGetTicket)
}

// generateSecureTicket generates a cryptographically secure random ticket using ULID.
func generateSecureTicket() (string, error) {
	return ulid.Make().String(), nil
}