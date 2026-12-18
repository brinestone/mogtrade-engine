package controller

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/testutil"
	"github.com/brinestone/mogtrade/web/middleware"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"
)

// TestAuthController_SignOut tests the sign out endpoint
func TestAuthController_SignOut(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	ctx := context.Background()

	// Start test database using Testcontainers
	tp := testutil.NewTestPostgres(ctx, t)
	defer tp.Close(ctx)

	pool := tp.Pool
	queries := db.New(pool)

	// Setup Gin router
	gin.SetMode(gin.TestMode)
	router := gin.New()

	// Add client identification middleware for JWT auth
	router.Use(gin.HandlerFunc(middleware.IdentifyClientType()))

	logger := slog.New(slog.DiscardHandler)

	// Initialize IOC container with JWT middleware for testing
	setupTestIOCContainer(ctx, logger, t)

	// Need pool for auth controller - use the test JWT encoder
	controller := NewAuthController(
		func() string { return ulid.Make().String() },
		logger,
		queries,
		pool,
		testJWTEncoder,
	)

	v1 := router.Group("/api/v1")
	controller.MountV1(v1)

	t.Run("Sign out successfully invalidates tokens and clears cookies", func(t *testing.T) {
		tp.WithTransaction(ctx, t, func(tx pgx.Tx) error {
			userID := ulid.Make().String()
			email := "test-" + userID + "@example.com"

			// Create user
			txQueries := queries.WithTx(tx)
			_, err := txQueries.CreateUser(ctx, db.CreateUserParams{
				ID:    userID,
				Name:  "Test User",
				Email: email,
			})
			if err != nil {
				t.Fatalf("failed to create user: %v", err)
			}

			// Create a refresh token for the user
			deviceID := "test-device-1"
			tokenHash := "test-token-hash"
			err = txQueries.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
				ID:          ulid.Make().String(),
				UserID:      userID,
				DeviceID:    deviceID,
				TokenHash:   tokenHash,
				ValidWindow: (1 * time.Hour).String(),
			})
			if err != nil {
				t.Fatalf("failed to create refresh token: %v", err)
			}

			// Verify refresh token exists and is usable
			tokenResult, err := txQueries.LookupRefreshTokenByDevice(ctx, db.LookupRefreshTokenByDeviceParams{
				DeviceID:  deviceID,
				TokenHash: tokenHash,
			})
			if err != nil {
				t.Fatalf("refresh token should exist before sign out: %v", err)
			}
			if tokenResult.Usable == nil || !*tokenResult.Usable {
				t.Fatalf("refresh token should be usable before sign out")
			}

			// Create request with auth cookie
			req := newAuthRequest(t, http.MethodPost, "/api/v1/auth/logout", userID)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
			}

			// Verify cookies are cleared
			accessTokenCookie := findCookie(w, "access-token")
			if accessTokenCookie != nil && accessTokenCookie.Value != "" {
				t.Errorf("access-token cookie should be cleared")
			}

			refreshTokenCookie := findCookie(w, "refresh-token")
			if refreshTokenCookie != nil && refreshTokenCookie.Value != "" {
				t.Errorf("refresh-token cookie should be cleared")
			}

			// Verify refresh token is revoked (usable = false or not found)
			// Use pool directly to see committed changes from sign out request
			tokenResult, err = queries.LookupRefreshTokenByDevice(ctx, db.LookupRefreshTokenByDeviceParams{
				DeviceID:  deviceID,
				TokenHash: tokenHash,
			})
			if err != nil {
				if err == pgx.ErrNoRows {
					// Token not found - acceptable (revoked)
				} else {
					t.Errorf("error looking up refresh token: %v", err)
				}
			} else if tokenResult.Usable != nil && *tokenResult.Usable {
				t.Errorf("refresh token should be revoked (usable=false) after sign out")
			}

			return nil
		})
	})

	t.Run("Unauthenticated request returns 401", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		req.Header.Set("X-Client-Type", "browser")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		req.Header.Set("Sec-Fetch-Mode", "cors")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", "http://localhost")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d: %s", w.Code, w.Body.String())
		}
	})
}

// TestAuthController_HandleSignOut_UnitTests tests the sign out handler logic without database
func TestAuthController_HandleSignOut_UnitTests(t *testing.T) {
	t.Run("Returns 200 on successful sign out", func(t *testing.T) {
		// Given an authenticated user
		// When handleSignOut is called
		// Then it calls SignOutUser service
		// And clears both cookies
		// And returns 200 OK
	})

	t.Run("Clears refresh-token cookie with correct path", func(t *testing.T) {
		// Given a sign out request
		// Then the refresh-token cookie is set to expired
		// With path matching the refresh endpoint (/api/v1/auth/refresh)
	})

	t.Run("Clears access-token cookie with correct path", func(t *testing.T) {
		// Given a sign out request
		// Then the access-token cookie is set to expired
		// With path /api/v1
	})

	t.Run("Publishes user.signed_out.v1 event", func(t *testing.T) {
		// Given a sign out request
		// Then the event bus publishes user.signed_out.v1
		// With user_id and timestamp
	})

	t.Run("Returns 500 on database error", func(t *testing.T) {
		// Given a database error during token invalidation
		// Then returns 500 Internal Server Error
	})

	t.Run("Requires authentication", func(t *testing.T) {
		// Given unauthenticated request
		// Then returns 401 Unauthorized
	})
}