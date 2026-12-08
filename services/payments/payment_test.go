package payments

import (
	"context"
	"errors"
	"testing"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/shopspring/decimal"
)

// MockPaymentService implements contract.DepositProcessor for testing
type MockPaymentService struct {
	deposits      map[string]contract.PaymentIntent
	payouts       map[string]contract.PayoutResult
	shouldFail    bool
	failureReason string
}

func NewMockPaymentService() *MockPaymentService {
	return &MockPaymentService{
		deposits: make(map[string]contract.PaymentIntent),
		payouts:  make(map[string]contract.PayoutResult),
	}
}

func (m *MockPaymentService) InitializeDeposit(ctx context.Context, p contract.InitializeDepositParams) (contract.PaymentIntent, error) {
	if m.shouldFail {
		return contract.PaymentIntent{}, errors.New(m.failureReason)
	}
	// InitializeDepositParams is 'any' type, so we need to handle it as map
	var clientID, amountStr, currency string
	var metadata map[string]any
	if paramsMap, ok := p.(map[string]any); ok {
		if v, ok := paramsMap["client_id"].(string); ok {
			clientID = v
		}
		if v, ok := paramsMap["amount"].(decimal.Decimal); ok {
			amountStr = v.String()
		}
		if v, ok := paramsMap["currency"].(string); ok {
			currency = v
		}
		if v, ok := paramsMap["metadata"].(map[string]any); ok {
			metadata = v
		}
	}
	if clientID == "" {
		clientID = "client-default"
	}
	if amountStr == "" {
		amountStr = "0"
	}
	if currency == "" {
		currency = "USD"
	}
	intent := contract.PaymentIntent{
		ID:               "dep-" + clientID,
		ProviderRef:      "provider-" + clientID,
		Provider:         "mock",
		Amount:           decimal.RequireFromString(amountStr),
		Currency:         currency,
		Status:           contract.PaymentStatusPending,
		AuthorizationURL: "",
		ClientSecret:     "client-secret-" + clientID,
		Metadata:         metadata,
	}
	m.deposits[clientID] = intent
	return intent, nil
}

func (m *MockPaymentService) VerifyDeposit(ctx context.Context, providerRef string) (contract.PaymentIntent, error) {
	if m.shouldFail {
		return contract.PaymentIntent{}, errors.New(m.failureReason)
	}
	for _, dep := range m.deposits {
		if dep.ProviderRef == providerRef {
			return dep, nil
		}
	}
	return contract.PaymentIntent{}, errors.New("deposit not found")
}

func (m *MockPaymentService) CreatePayout(ctx context.Context, p contract.CreatePayoutParams) (contract.PayoutResult, error) {
	if m.shouldFail {
		return contract.PayoutResult{}, errors.New(m.failureReason)
	}
	result := contract.PayoutResult{
		ID:          "payout-" + p.ClientID,
		ProviderRef: "provider-payout-" + p.ClientID,
		Status:      contract.PaymentStatusPending,
		Metadata:    p.Metadata,
	}
	m.payouts[p.ClientID] = result
	return result, nil
}

func (m *MockPaymentService) VerifyPayout(ctx context.Context, providerRef string) (contract.PayoutResult, error) {
	if m.shouldFail {
		return contract.PayoutResult{}, errors.New(m.failureReason)
	}
	for _, payout := range m.payouts {
		if payout.ProviderRef == providerRef {
			return payout, nil
		}
	}
	return contract.PayoutResult{}, errors.New("payout not found")
}

func (m *MockPaymentService) VerifySignature(rawBody []byte, signatureHeader string) bool {
	return !m.shouldFail
}

func (m *MockPaymentService) ParseEvent(rawBody []byte) (contract.PaymentEvent, error) {
	if m.shouldFail {
		return contract.PaymentEvent{}, errors.New(m.failureReason)
	}
	return contract.PaymentEvent{}, nil
}

func TestNewPaymentService(t *testing.T) {
	service := NewPaymentService(nil, nil)
	if service == nil {
		t.Fatal("NewPaymentService should not return nil")
	}
	if service.repo != nil {
		t.Error("service.repo should be nil when nil is passed")
	}
	if service.logger != nil {
		t.Error("service.logger should be nil when nil is passed")
	}
}

func TestPaymentServiceStruct(t *testing.T) {
	service := NewPaymentService(nil, nil)
	if service == nil {
		t.Fatal("NewPaymentService should not return nil")
	}
}

func TestPaymentStatusConstants(t *testing.T) {
	tests := []struct {
		name  string
		value PaymentStatus
	}{
		{"pending", PaymentStatusPending},
		{"processed", PaymentStatusProcessed},
		{"failed", PaymentStatusFailed},
		{"refunded", PaymentStatusRefunded},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value == "" {
				t.Errorf("%s should not be empty", tt.name)
			}
			if string(tt.value) != tt.name {
				t.Errorf("expected %s, got %s", tt.name, string(tt.value))
			}
		})
	}
}

func TestPaymentStruct(t *testing.T) {
	payment := Payment{
		ID:                  "pay-123",
		WalletTransactionID: nil,
		Amount:              decimal.NewFromInt(1000),
		Currency:            "USD",
		PaymentMethod:       "stripe",
		Status:              PaymentStatusProcessed,
		Intent:              "deposit",
		ExternalID:          "ext-123",
		Notes:               "test payment",
		CreatedAt:           "2024-01-01T00:00:00Z",
		UpdatedAt:           "2024-01-01T00:00:00Z",
	}

	if payment.ID != "pay-123" {
		t.Errorf("ID mismatch")
	}
	if !payment.Amount.Equal(decimal.NewFromInt(1000)) {
		t.Errorf("Amount mismatch")
	}
	if payment.Currency != "USD" {
		t.Errorf("Currency mismatch")
	}
	if payment.Status != PaymentStatusProcessed {
		t.Errorf("Status mismatch")
	}
}

func TestMockPaymentService(t *testing.T) {
	ctx := context.Background()
	mock := NewMockPaymentService()

	t.Run("InitializeDeposit", func(t *testing.T) {
		params := map[string]any{
			"amount":    decimal.NewFromInt(100),
			"currency":  "USD",
			"client_id": "client-1",
		}
		result, err := mock.InitializeDeposit(ctx, params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.ID != "dep-client-1" {
			t.Errorf("expected ID 'dep-client-1', got %s", result.ID)
		}
		if result.Provider != "mock" {
			t.Errorf("expected provider 'mock', got %s", result.Provider)
		}
	})

	t.Run("VerifyDeposit", func(t *testing.T) {
		// First create a deposit
		params := map[string]any{
			"amount":    decimal.NewFromInt(100),
			"currency":  "USD",
			"client_id": "client-2",
		}
		mock.InitializeDeposit(ctx, params)

		result, err := mock.VerifyDeposit(ctx, "provider-client-2")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.ProviderRef != "provider-client-2" {
			t.Errorf("expected provider ref 'provider-client-2', got %s", result.ProviderRef)
		}
	})

	t.Run("CreatePayout", func(t *testing.T) {
		params := contract.CreatePayoutParams{
			Amount:           decimal.NewFromInt(50),
			Currency:         "USD",
			ClientID:         "client-3",
			RecipientInfo:    "account-123",
			IdempotencyToken: "idem-123",
		}
		result, err := mock.CreatePayout(ctx, params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.ID != "payout-client-3" {
			t.Errorf("expected ID 'payout-client-3', got %s", result.ID)
		}
		if result.Status != contract.PaymentStatusPending {
			t.Errorf("expected status pending, got %s", result.Status)
		}
	})

	t.Run("VerifyPayout", func(t *testing.T) {
		// First create a payout
		params := contract.CreatePayoutParams{
			Amount:           decimal.NewFromInt(50),
			Currency:         "USD",
			ClientID:         "client-4",
			RecipientInfo:    "account-456",
			IdempotencyToken: "idem-456",
		}
		mock.CreatePayout(ctx, params)

		result, err := mock.VerifyPayout(ctx, "provider-payout-client-4")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.ProviderRef != "provider-payout-client-4" {
			t.Errorf("expected provider ref 'provider-payout-client-4', got %s", result.ProviderRef)
		}
	})

	t.Run("VerifySignature", func(t *testing.T) {
		result := mock.VerifySignature([]byte("test"), "sig")
		if !result {
			t.Error("expected true from mock")
		}

		mock.shouldFail = true
		mock.failureReason = "signature verification failed"
		result = mock.VerifySignature([]byte("test"), "sig")
		if result {
			t.Error("expected false when configured to fail")
		}
	})

	t.Run("ParseEvent", func(t *testing.T) {
		mock.shouldFail = false
		event, err := mock.ParseEvent([]byte("{}"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if event.Type != "" {
			t.Errorf("expected empty event type")
		}
	})

	t.Run("Error simulation", func(t *testing.T) {
		mock.shouldFail = true
		mock.failureReason = "simulated failure"

		_, err := mock.InitializeDeposit(ctx, map[string]any{})
		if err == nil {
			t.Error("expected error when configured to fail")
		}
		if err.Error() != "simulated failure" {
			t.Errorf("expected 'simulated failure', got: %v", err)
		}
	})
}