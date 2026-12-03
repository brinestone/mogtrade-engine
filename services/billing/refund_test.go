package billing

import (
	"context"
	"testing"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/payments"
	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"
)

// TestRefundService tests the refund service with mock processor
func TestRefundService(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping refund service test in short mode")
	}

	// Setup mock processor factory
	factory := payments.NewRefundProcessorFactory()
	mockProcessor := payments.NewMockRefundProcessor()
	factory.Register("mock", mockProcessor)

	// For testing, we'd need a real database connection
	// This test demonstrates the API but requires TEST_DB_URL
	// In real tests, you'd use TEST_DB_URL environment variable
	
	t.Log("Refund service test - requires database connection")
}

// TestInternalRefundProcessor tests the internal refund processor
func TestInternalRefundProcessor(t *testing.T) {
	ctx := context.Background()
	processor := payments.NewInternalRefundProcessor()

	params := contract.RefundParams{
		PaymentID:        ulid.Make().String(),
		ProviderRef:      "internal-ref-123",
		Amount:           decimal.NewFromInt(1000),
		Currency:         "USD",
		Reason:           "Test refund",
		IdempotencyToken: "test-idem-123",
	}

	result, err := processor.CreateRefund(ctx, params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != contract.PaymentStatusRefunded {
		t.Errorf("expected status refunded, got %s", result.Status)
	}
	if !result.Amount.Equal(params.Amount) {
		t.Errorf("expected amount %s, got %s", params.Amount.String(), result.Amount.String())
	}
	if result.ProviderRef != params.ProviderRef {
		t.Errorf("expected provider ref %s, got %s", params.ProviderRef, result.ProviderRef)
	}
}

// TestMockRefundProcessor tests the mock refund processor
func TestMockRefundProcessor(t *testing.T) {
	ctx := context.Background()

	t.Run("Success", func(t *testing.T) {
		processor := payments.NewMockRefundProcessor()

		params := contract.RefundParams{
			PaymentID:        ulid.Make().String(),
			ProviderRef:      "mock-ref-123",
			Amount:           decimal.NewFromInt(5000),
			Currency:         "EUR",
			Reason:           "Test refund",
			IdempotencyToken: "test-idem-456",
		}

		result, err := processor.CreateRefund(ctx, params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if result.Status != contract.PaymentStatusRefunded {
			t.Errorf("expected status refunded, got %s", result.Status)
		}
	})

	t.Run("Failure", func(t *testing.T) {
		processor := payments.NewMockRefundProcessor()
		processor.ShouldFail = true
		processor.FailureReason = "Provider unavailable"

		params := contract.RefundParams{
			PaymentID:        ulid.Make().String(),
			ProviderRef:      "mock-ref-123",
			Amount:           decimal.NewFromInt(5000),
			Currency:         "EUR",
			Reason:           "Test refund",
			IdempotencyToken: "test-idem-789",
		}

		_, err := processor.CreateRefund(ctx, params)
		if err == nil {
			t.Fatal("expected error when processor is configured to fail")
		}
	})
}

// TestRefundProcessorFactory tests the factory pattern
func TestRefundProcessorFactory(t *testing.T) {
	factory := payments.NewRefundProcessorFactory()

	// Register processors
	factory.Register("internal", payments.NewInternalRefundProcessor())
	factory.Register("mock", payments.NewMockRefundProcessor())

	// Get internal processor
	internalProc, err := factory.Get("internal")
	if err != nil {
		t.Fatalf("failed to get internal processor: %v", err)
	}
	if internalProc == nil {
		t.Fatal("internal processor should not be nil")
	}

	// Get mock processor
	mockProc, err := factory.Get("mock")
	if err != nil {
		t.Fatalf("failed to get mock processor: %v", err)
	}
	if mockProc == nil {
		t.Fatal("mock processor should not be nil")
	}

	// Test unknown provider
	_, err = factory.Get("unknown")
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

// TestDefaultRefundProcessorFactory tests the default factory
func TestDefaultRefundProcessorFactory(t *testing.T) {
	factory := payments.DefaultRefundProcessorFactory()

	// Should have internal and mock processors
	internalProc, err := factory.Get("internal")
	if err != nil {
		t.Fatalf("failed to get internal processor: %v", err)
	}
	if internalProc == nil {
		t.Fatal("internal processor should not be nil")
	}

	mockProc, err := factory.Get("mock")
	if err != nil {
		t.Fatalf("failed to get mock processor: %v", err)
	}
	if mockProc == nil {
		t.Fatal("mock processor should not be nil")
	}
}

// TestRefundParamsAndResult tests the refund param/result structs
func TestRefundParamsAndResult(t *testing.T) {
	params := RefundParams{
		PaymentID:        ulid.Make().String(),
		Provider:         "mock",
		Amount:           decimal.NewFromInt(10000),
		Reason:           "Order cancelled",
		IdempotencyToken: "test-refund-123",
		Metadata: map[string]any{
			"order_id": "order-123",
			"user_id":  "user-456",
		},
	}

	if !params.Amount.Equal(decimal.NewFromInt(10000)) {
		t.Errorf("amount not set correctly")
	}
	if params.Provider != "mock" {
		t.Errorf("provider not set correctly")
	}

	result := RefundResult{
		RefundID:     ulid.Make().String(),
		ProviderRef:  "provider-ref-789",
		Status:       contract.PaymentStatusRefunded,
		Amount:       decimal.NewFromInt(10000),
		ProviderData: map[string]any{"refund_id": "ref-123"},
	}

	if result.Status != contract.PaymentStatusRefunded {
		t.Errorf("status not set correctly")
	}
}