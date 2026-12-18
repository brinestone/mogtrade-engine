package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/db"
	"github.com/oklog/ulid/v2"
)

// MockTokenEncoder implements contract.TokenEncoder for testing
type MockTokenEncoder struct{}

func (m *MockTokenEncoder) EncodeWithClaims(claims contract.BearerClaims, subject string) (string, error) {
	return "mock-access-token-" + subject, nil
}

// MockEventBus implements contract.EventBus for testing
type MockEventBus struct {
	PublishedEvents []PublishedEvent
}

type PublishedEvent struct {
	Topic   string
	Payload any
}

func (m *MockEventBus) Publish(topic string, payload any) error {
	m.PublishedEvents = append(m.PublishedEvents, PublishedEvent{Topic: topic, Payload: payload})
	return nil
}

func TestHashPassword(t *testing.T) {
	password := "test-password-123"

	hash1, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	if hash1 == "" {
		t.Fatal("hash should not be empty")
	}

	// Verify the same password works
	if !VerifyPassword(password, hash1) {
		t.Fatal("VerifyPassword should return true for correct password")
	}

	// Verify wrong password fails
	if VerifyPassword("wrong-password", hash1) {
		t.Fatal("VerifyPassword should return false for wrong password")
	}

	// Hashing same password twice should produce different hashes (different salts)
	hash2, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	if hash1 == hash2 {
		t.Fatal("hashes should be different due to random salt")
	}

	// But both should verify correctly
	if !VerifyPassword(password, hash2) {
		t.Fatal("second hash should also verify correctly")
	}
}

func TestVerifyPasswordEdgeCases(t *testing.T) {
	t.Run("empty password", func(t *testing.T) {
		hash, _ := HashPassword("")
		if !VerifyPassword("", hash) {
			t.Error("empty password should verify")
		}
		if VerifyPassword("not-empty", hash) {
			t.Error("non-empty password should not verify against empty hash")
		}
	})

	t.Run("invalid hash format", func(t *testing.T) {
		if VerifyPassword("password", "not-a-valid-hex") {
			t.Error("invalid hex should return false")
		}
		if VerifyPassword("password", "abc") {
			t.Error("too short hex should return false")
		}
	})

	t.Run("wrong hash length", func(t *testing.T) {
		// Valid hash is saltLen + keyLen = 48 bytes = 96 hex chars
		shortHash := "00" // too short
		if VerifyPassword("password", shortHash) {
			t.Error("short hash should return false")
		}
		longHash := "00" + strings.Repeat("0", 94) // too long
		if VerifyPassword("password", longHash) {
			t.Error("long hash should return false")
		}
	})
}

func TestGenerateAuthTokenPairs(t *testing.T) {
	encoder := &MockTokenEncoder{}

	user := db.User{
		ID:            "user-123",
		Name:          "Test User",
		Email:         "test@example.com",
		Image:         nil,
		EmailVerified: true,
	}

	kycStatus := contract.KYCVerified

	accessToken, refreshToken, err := generateAuthTokenPairs(user, kycStatus, encoder)
	if err != nil {
		t.Fatalf("generateAuthTokenPairs failed: %v", err)
	}

	if accessToken == "" {
		t.Error("AccessToken should not be empty")
	}
	if refreshToken == "" {
		t.Error("RefreshToken should not be empty")
	}
	if accessToken != "mock-access-token-user-123" {
		t.Errorf("unexpected access token: %s", accessToken)
	}
	// Refresh token is derived from access token + salt
	// Just verify it's not empty and different from access token
	if refreshToken == accessToken {
		t.Error("refresh token should be different from access token")
	}
}

func TestGenerateAuthTokenPairsWithDifferentKYCStatuses(t *testing.T) {
	encoder := &MockTokenEncoder{}

	user := db.User{
		ID:            "user-456",
		Name:          "Another User",
		Email:         "another@example.com",
		Image:         nil,
		EmailVerified: false,
	}

	testCases := []struct {
		name      string
		kycStatus contract.KYCStatus
	}{
		{"pending", contract.KYCPending},
		{"verifying", contract.KYCVerifying},
		{"verified", contract.KYCVerified},
		{"rejected", contract.KYCRejected},
		{"expired", contract.KYCExpired},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			accessToken, refreshToken, err := generateAuthTokenPairs(user, tc.kycStatus, encoder)
			if err != nil {
				t.Fatalf("generateAuthTokenPairs failed: %v", err)
			}

			if accessToken == "" {
				t.Error("AccessToken should not be empty")
			}
			if refreshToken == "" {
				t.Error("RefreshToken should not be empty")
			}
			if accessToken != "mock-access-token-user-456" {
				t.Errorf("unexpected access token: %s", accessToken)
			}
		})
	}
}

func TestGetUserClaims(t *testing.T) {
	user := db.User{
		ID:            "user-789",
		Name:          "Claim User",
		Email:         "claims@example.com",
		Image:         strPtr("https://example.com/avatar.png"),
		EmailVerified: true,
	}

	kycStatus := contract.KYCVerified

	claims := getUserClaims(&user, kycStatus)

	if claims.KYCStatus != kycStatus {
		t.Errorf("KYCStatus mismatch: got %s, expected %s", claims.KYCStatus, kycStatus)
	}
	if claims.DisplayName != user.Name {
		t.Errorf("DisplayName mismatch: got %s, expected %s", claims.DisplayName, user.Name)
	}
	if claims.Email != user.Email {
		t.Errorf("Email mismatch: got %s, expected %s", claims.Email, user.Email)
	}
	if claims.EmailVerified != user.EmailVerified {
		t.Errorf("EmailVerified mismatch: got %v, expected %v", claims.EmailVerified, user.EmailVerified)
	}
	if claims.Photo == nil || *claims.Photo != *user.Image {
		t.Errorf("Photo mismatch: got %v, expected %v", claims.Photo, user.Image)
	}
}

func TestGetUserClaimsWithNilImage(t *testing.T) {
	user := db.User{
		ID:            "user-999",
		Name:          "No Image User",
		Email:         "noimage@example.com",
		Image:         nil,
		EmailVerified: false,
	}

	kycStatus := contract.KYCPending

	claims := getUserClaims(&user, kycStatus)

	if claims.Photo != nil {
		t.Errorf("Photo should be nil, got %v", claims.Photo)
	}
	if claims.KYCStatus != kycStatus {
		t.Errorf("KYCStatus mismatch: got %s, expected %s", claims.KYCStatus, kycStatus)
	}
	if claims.DisplayName != user.Name {
		t.Errorf("DisplayName mismatch: got %s, expected %s", claims.DisplayName, user.Name)
	}
}

func TestErrorDefinitions(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"ErrNoAuthAccountFound", ErrNoAuthAccountFound},
		{"ErrInavlidCredentials", ErrInvalidCredentials},
		{"ErrAccountAlreadyExists", ErrAccountAlreadyExists},
		{"ErrRefreshTokenUnusable", ErrRefreshTokenUnusable},
		{"ErrUserNotFound", ErrUserNotFound},
		{"ErrRefreshTokenNotFound", ErrRefreshTokenNotFound},
		{"ErrVerificationNotFound", ErrVerificationNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err == nil {
				t.Errorf("%s should not be nil", tt.name)
			}
			if tt.err.Error() == "" {
				t.Errorf("%s should have non-empty error message", tt.name)
			}
		})
	}
}

func TestSignUpResultStructure(t *testing.T) {
	idGen := func() string { return ulid.Make().String() }
	userId := idGen()
	accountId := idGen()
	timestamp := time.Now()

	result := SignUpResult{
		Timestamp:       timestamp,
		UserId:          userId,
		AccountProvider: db.AccountProviderCredential,
		AccountId:       accountId,
	}

	if result.Timestamp != timestamp {
		t.Errorf("Timestamp mismatch")
	}
	if result.UserId != userId {
		t.Errorf("UserId mismatch")
	}
	if result.AccountProvider != db.AccountProviderCredential {
		t.Errorf("AccountProvider mismatch")
	}
	if result.AccountId != accountId {
		t.Errorf("AccountId mismatch")
	}
}

func TestSignInResultStructure(t *testing.T) {
	result := SignInResult{
		AccessToken:  "access-token-123",
		RefreshToken: "refresh-token-456",
	}

	if result.AccessToken != "access-token-123" {
		t.Errorf("AccessToken mismatch")
	}
	if result.RefreshToken != "refresh-token-456" {
		t.Errorf("RefreshToken mismatch")
	}
}

func TestCredentialSignUpInputStructure(t *testing.T) {
	input := CredentialSignUpInput{
		Name:       "Test User",
		Identifier: "test@example.com",
		Password:   "password123",
		Email:      "test@example.com",
		Photo:      "https://example.com/photo.jpg",
	}

	if input.Name != "Test User" {
		t.Errorf("Name mismatch")
	}
	if input.Identifier != "test@example.com" {
		t.Errorf("Identifier mismatch")
	}
	if input.Password != "password123" {
		t.Errorf("Password mismatch")
	}
	if input.Email != "test@example.com" {
		t.Errorf("Email mismatch")
	}
	if input.Photo != "https://example.com/photo.jpg" {
		t.Errorf("Photo mismatch")
	}
}

func TestCredentialSignInInputStructure(t *testing.T) {
	lifetime := 24 * time.Hour
	input := CredentialSignInInput{
		RefreshTokenId:       "rt-123",
		Identifier:           "test@example.com",
		Password:             "password123",
		DeviceId:             "device-456",
		RefreshTokenLifetime: lifetime,
	}

	if input.RefreshTokenId != "rt-123" {
		t.Errorf("RefreshTokenId mismatch")
	}
	if input.Identifier != "test@example.com" {
		t.Errorf("Identifier mismatch")
	}
	if input.Password != "password123" {
		t.Errorf("Password mismatch")
	}
	if input.DeviceId != "device-456" {
		t.Errorf("DeviceId mismatch")
	}
	if input.RefreshTokenLifetime != lifetime {
		t.Errorf("RefreshTokenLifetime mismatch")
	}
}

func TestRotateAccessTokenInputStructure(t *testing.T) {
	lifetime := 12 * time.Hour
	input := RotateAccessTokenInput{
		RefreshTokenId: "rt-789",
		DeviceId:       "device-789",
		Hash:           "hash-abc",
		Lifetime:       lifetime,
	}

	if input.RefreshTokenId != "rt-789" {
		t.Errorf("RefreshTokenId mismatch")
	}
	if input.DeviceId != "device-789" {
		t.Errorf("DeviceId mismatch")
	}
	if input.Hash != "hash-abc" {
		t.Errorf("Hash mismatch")
	}
	if input.Lifetime != lifetime {
		t.Errorf("Lifetime mismatch")
	}
}

func TestBeginPasswordResetParamsStructure(t *testing.T) {
	input := BeginPasswordResetParams{
		Email:          "reset@example.com",
		VerificationId: "ver-123",
	}

	if input.Email != "reset@example.com" {
		t.Errorf("Email mismatch")
	}
	if input.VerificationId != "ver-123" {
		t.Errorf("VerificationId mismatch")
	}
}

func TestFinishPasswordResetParamsStructure(t *testing.T) {
	input := FinishPasswordResetParams{
		NewPassword:       "newpassword123",
		VerificationToken: "token-456",
	}

	if input.NewPassword != "newpassword123" {
		t.Errorf("NewPassword mismatch")
	}
	if input.VerificationToken != "token-456" {
		t.Errorf("VerificationToken mismatch")
	}
}

func TestResetPasswordRequestInputStructure(t *testing.T) {
	lifetime := 1 * time.Hour
	input := ResetPasswordRequestInput{
		IpAddress:      "127.0.0.1",
		CallbackUrl:    "https://example.com/reset",
		Email:          "reset@example.com",
		ValidWindow:    lifetime,
		VerificationId: "ver-789",
	}

	if input.IpAddress != "127.0.0.1" {
		t.Errorf("IpAddress mismatch")
	}
	if input.CallbackUrl != "https://example.com/reset" {
		t.Errorf("CallbackUrl mismatch")
	}
	if input.Email != "reset@example.com" {
		t.Errorf("Email mismatch")
	}
	if input.ValidWindow != lifetime {
		t.Errorf("ValidWindow mismatch")
	}
	if input.VerificationId != "ver-789" {
		t.Errorf("VerificationId mismatch")
	}
}

func TestResetPasswordRequestOutputStructure(t *testing.T) {
	output := ResetPasswordRequestOutput{
		RawToken:  "raw-token-123",
		UserEmail: "user@example.com",
	}

	if output.RawToken != "raw-token-123" {
		t.Errorf("RawToken mismatch")
	}
	if output.UserEmail != "user@example.com" {
		t.Errorf("UserEmail mismatch")
	}
}

func TestSignOutUserEventStructure(t *testing.T) {
	bus := &MockEventBus{}
	userID := "user-456"
	before := time.Now().UTC().Add(-time.Second)

	err := bus.Publish("user.signed_out.v1", map[string]any{
		"user_id":   userID,
		"timestamp": time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("Publish failed: %v", err)
	}

	after := time.Now().UTC().Add(time.Second)

	payload := bus.PublishedEvents[0].Payload.(map[string]any)
	timestamp := payload["timestamp"].(time.Time)

	if timestamp.Before(before) || timestamp.After(after) {
		t.Errorf("timestamp should be close to now, got %v", timestamp)
	}
	if payload["user_id"] != userID {
		t.Errorf("user_id mismatch: got %v, expected %s", payload["user_id"], userID)
	}
}

// Test that SignOutUser function exists and has correct signature
func TestSignOutUserSignature(t *testing.T) {
	// This test verifies the function signature compiles
	// If it compiles, the test passes
	var _ func(ctx context.Context, q *db.Queries, userID string, bus contract.EventBus) error = SignOutUser
	_ = SignOutUser // reference to avoid unused error
}

func strPtr(s string) *string {
	return &s
}