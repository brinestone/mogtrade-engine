package controller

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/adapter"
	"github.com/brinestone/mogtrade/web/middleware"
	"github.com/brinestone/mogtrade/infra/events"
	"go-slim.dev/ioc"
)

var testJWTEncoder *adapter.JwtAdapter

// findCookie finds a cookie by name in the response
func findCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// setupTestIOCContainer initializes the IOC container with JWT middleware dependencies for testing
// Binds to the default container so ProvideJWTMiddleware(context.TODO()) can find it
func setupTestIOCContainer(ctx context.Context, logger *slog.Logger, t *testing.T) {
	t.Helper()
	// Create a test JWT adapter (TokenVerifier)
	tokenVerifier := adapter.NewJwtTokenEncoder(
		"test-secret-key-for-testing-only",
		1*time.Hour,
		[]string{"test"},
		"test-issuer",
	)
	testJWTEncoder = tokenVerifier

	// Bind the logger and token verifier to the default IOC container
	ioc.Bind(logger)
	ioc.Bind(tokenVerifier)

	// Bind an in-memory event bus
	eventBus := events.UseInMemoryEventBus()
	ioc.Bind(eventBus)

	// Register the JWT middleware factory
	ioc.NamedFactory("middleware.jwt", middleware.RequireAuth)
}

// generateTestJWT generates a valid test JWT token using the test JWT encoder
func generateTestJWT(userID string) string {
	if testJWTEncoder == nil {
		// Fallback for unit tests without IOC setup
		return "test-jwt-" + userID
	}
	token, err := testJWTEncoder.EncodeWithClaims(contract.BearerClaims{}, userID)
	if err != nil {
		panic("failed to generate test JWT: " + err.Error())
	}
	return token
}

// newAuthRequest creates an authenticated HTTP request with proper browser headers
// for the JWT middleware's client identification
func newAuthRequest(t *testing.T, method, path, userID string) *http.Request {
	t.Helper()
	req, _ := http.NewRequest(method, path, nil)
	// JWT middleware expects cookie for browser clients
	req.Header.Set("Cookie", "access-token="+generateTestJWT(userID))
	// Explicitly set client type to browser (checked first by IdentifyClientType)
	req.Header.Set("X-Client-Type", "browser")
	// Set browser-like headers for client identification middleware
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", "http://localhost")
	return req
}

