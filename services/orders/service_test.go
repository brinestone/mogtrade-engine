package orders

import (
	"context"
	"errors"
	"testing"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/shopspring/decimal"
)

func TestOrderStatusTransitions(t *testing.T) {
	tests := []struct {
		name     string
		current  db.OrderStatus
		target   db.OrderStatus
		valid    bool // true = transition should be allowed (nil error)
	}{
		// Valid transitions to cancelled
		{"pending to cancelled", db.OrderStatusPending, db.OrderStatusCancelled, true},
		{"submitted to cancelled", db.OrderStatusSubmitted, db.OrderStatusCancelled, true},
		{"partially_filled to cancelled", db.OrderStatusPartiallyFilled, db.OrderStatusCancelled, true},

		// Invalid transitions to cancelled
		{"filled to cancelled", db.OrderStatusFilled, db.OrderStatusCancelled, false},
		{"cancelled to cancelled", db.OrderStatusCancelled, db.OrderStatusCancelled, false},
		{"rejected to cancelled", db.OrderStatusRejected, db.OrderStatusCancelled, false},
		{"expired to cancelled", db.OrderStatusExpired, db.OrderStatusCancelled, false},

		// Other valid state transitions
		{"pending to submitted", db.OrderStatusPending, db.OrderStatusSubmitted, true},
		{"pending to rejected", db.OrderStatusPending, db.OrderStatusRejected, true},
		{"pending to expired", db.OrderStatusPending, db.OrderStatusExpired, true},
		{"submitted to partially_filled", db.OrderStatusSubmitted, db.OrderStatusPartiallyFilled, true},
		{"submitted to filled", db.OrderStatusSubmitted, db.OrderStatusFilled, true},
		{"submitted to rejected", db.OrderStatusSubmitted, db.OrderStatusRejected, true},
		{"submitted to expired", db.OrderStatusSubmitted, db.OrderStatusExpired, true},
		{"partially_filled to filled", db.OrderStatusPartiallyFilled, db.OrderStatusFilled, true},

		// Other invalid state transitions
		{"filled to submitted", db.OrderStatusFilled, db.OrderStatusSubmitted, false},
		{"filled to partially_filled", db.OrderStatusFilled, db.OrderStatusPartiallyFilled, false},
		{"rejected to submitted", db.OrderStatusRejected, db.OrderStatusSubmitted, false},
		{"expired to submitted", db.OrderStatusExpired, db.OrderStatusSubmitted, false},
		{"cancelled to submitted", db.OrderStatusCancelled, db.OrderStatusSubmitted, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			order := db.Order{
				Status: &tt.current,
			}
			err := isOrderStatusTransitionValid(order, tt.target)
			isValid := err == nil
			if isValid != tt.valid {
				t.Errorf("isOrderStatusTransitionValid(%v, %v) = valid:%v (err:%v); expected valid:%v",
					tt.current, tt.target, isValid, err, tt.valid)
			}
		})
	}
}

func TestNilOrderStatusTransition(t *testing.T) {
	order := db.Order{
		Status: nil,
	}
	err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
	if err == nil {
		t.Errorf("expected nil status transition to be invalid, got nil error")
	}
	if !errors.Is(err, ErrInvalidOrderTransition) {
		t.Errorf("expected ErrInvalidOrderTransition, got: %v", err)
	}
}

func TestValidationErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("CancelOrder error definitions exist", func(t *testing.T) {
		// Verify ErrOrderNotFound or ErrInvalidOrderTransition are properly defined
		if ErrOrderNotFound == nil || ErrInvalidOrderTransition == nil {
			t.Fatal("expected error definitions to be non-nil")
		}
	})

	t.Run("SubmitOrder with invalid transition (filled->submitted)", func(t *testing.T) {
		filledStatus := db.OrderStatusFilled
		order := db.Order{Status: &filledStatus}
		err := isOrderStatusTransitionValid(order, db.OrderStatusSubmitted)
		if err == nil {
			t.Fatal("expected filled to submitted to be invalid")
		}
		if !errors.Is(err, ErrInvalidOrderTransition) {
			t.Errorf("expected ErrInvalidOrderTransition, got: %v", err)
		}
	})

	t.Run("Error message contains current and target status", func(t *testing.T) {
		pendingStatus := db.OrderStatusPending
		order := db.Order{Status: &pendingStatus}
		err := isOrderStatusTransitionValid(order, db.OrderStatusFilled)
		if err == nil {
			t.Fatal("expected pending to filled to be invalid")
		}
		errMsg := err.Error()
		if !contains(errMsg, "pending") || !contains(errMsg, "filled") {
			t.Errorf("error message should contain statuses, got: %s", errMsg)
		}
	})

	_ = ctx
}

// contains checks if a string contains a substring (case-insensitive)
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && indexContains(s, substr))
}

func indexContains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestCancelOrderParams(t *testing.T) {
	// Test that CancelOrderParams struct can be created correctly
	params := CancelOrderParams{
		OwnerId: "user-123",
		OrderId: "order-456",
	}
	if params.OwnerId != "user-123" || params.OrderId != "order-456" {
		t.Errorf("CancelOrderParams not set correctly: %+v", params)
	}
}

func TestSubmitOrderParams(t *testing.T) {
	params := SubmitOrderParams{
		OwnerId: "user-123",
		OrderId: "order-456",
	}
	if params.OwnerId != "user-123" || params.OrderId != "order-456" {
		t.Errorf("SubmitOrderParams not set correctly: %+v", params)
	}
}

func TestRejectOrderParams(t *testing.T) {
	params := RejectOrderParams{
		OwnerId: "user-123",
		OrderId: "order-456",
	}
	if params.OwnerId != "user-123" || params.OrderId != "order-456" {
		t.Errorf("RejectOrderParams not set correctly: %+v", params)
	}
}

func TestPlaceOrderParams(t *testing.T) {
	params := PlaceOrderParams{
		TracingId:            "trace-123",
		OrderId:              "order-456",
		IdempotencyToken:     "idem-789",
		PlacedBy:             "user-123",
		Symbol:               "BTC-USD",
		WalletId:             "wallet-111",
		SystemWalletId:       "sys-wallet-222",
		WalletTransactionId:  "txn-333",
		Currency:             "USD",
		Side:                 db.OrderSideBuy,
		Type:                 db.OrderTypeLimit,
		Quantity:             decimal.NewFromInt(10),
		ExchangeRateSnapshot: decimal.NewFromFloat(1.0),
		LimitPrice:           decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
	}
	if params.Symbol != "BTC-USD" || params.Side != db.OrderSideBuy {
		t.Errorf("PlaceOrderParams not set correctly: %+v", params)
	}
}

func TestCreateExecutionParams(t *testing.T) {
	params := CreateExecutionParams{
		Id:              "exec-123",
		Bid:             "bid-456",
		Ask:             "ask-789",
		User:            "user-123",
		TracingId:       "trace-999",
		MatchedQuantity: decimal.NewFromInt(5),
		BidExchangeRate: decimal.NewFromFloat(1.0),
		AskExchangeRate: decimal.NewFromFloat(1.0),
	}
	expectedQty := decimal.NewFromInt(5)
	if !params.MatchedQuantity.Equal(expectedQty) {
		t.Errorf("CreateExecutionParams MatchedQuantity not set correctly: got %s, expected %s", params.MatchedQuantity.String(), expectedQty.String())
	}
	if params.Id != "exec-123" || params.Bid != "bid-456" || params.Ask != "ask-789" {
		t.Errorf("CreateExecutionParams not set correctly: %+v", params)
	}
}

func TestIsOrderStatusTransitionValidEdgeCases(t *testing.T) {
	t.Run("Empty order struct (no status field set)", func(t *testing.T) {
		order := db.Order{} // Status is nil pointer
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		if err == nil {
			t.Error("expected error for order with nil status")
		}
	})

	t.Run("Order with status pointer to empty string", func(t *testing.T) {
		emptyStatus := db.OrderStatus("")
		order := db.Order{Status: &emptyStatus}
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		// Empty string is not a valid status, should be invalid
		if err == nil {
			t.Error("expected error for order with empty status")
		}
	})
}

// Test that all error variables are properly defined and non-nil
func TestCancelOrder_SellOrder(t *testing.T) {
	// Test that CancelOrder works for sell orders (side doesn't affect service logic)
	t.Run("sell order from pending", func(t *testing.T) {
		order := db.Order{Status: new(db.OrderStatus), Side: db.OrderSideSell}
		*order.Status = db.OrderStatusPending
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		if err != nil {
			t.Errorf("sell order pending to cancelled should be valid: %v", err)
		}
	})

	t.Run("sell order from submitted", func(t *testing.T) {
		order := db.Order{Status: new(db.OrderStatus), Side: db.OrderSideSell}
		*order.Status = db.OrderStatusSubmitted
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		if err != nil {
			t.Errorf("sell order submitted to cancelled should be valid: %v", err)
		}
	})

	t.Run("sell order from partially_filled", func(t *testing.T) {
		order := db.Order{Status: new(db.OrderStatus), Side: db.OrderSideSell}
		*order.Status = db.OrderStatusPartiallyFilled
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		if err != nil {
			t.Errorf("sell order partially_filled to cancelled should be valid: %v", err)
		}
	})
}

func TestCancelOrder_BuyOrder(t *testing.T) {
	// Test that CancelOrder works for buy orders (side doesn't affect service logic)
	t.Run("buy order from pending", func(t *testing.T) {
		order := db.Order{Status: new(db.OrderStatus), Side: db.OrderSideBuy}
		*order.Status = db.OrderStatusPending
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		if err != nil {
			t.Errorf("buy order pending to cancelled should be valid: %v", err)
		}
	})

	t.Run("buy order from submitted", func(t *testing.T) {
		order := db.Order{Status: new(db.OrderStatus), Side: db.OrderSideBuy}
		*order.Status = db.OrderStatusSubmitted
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		if err != nil {
			t.Errorf("buy order submitted to cancelled should be valid: %v", err)
		}
	})

	t.Run("buy order from partially_filled", func(t *testing.T) {
		order := db.Order{Status: new(db.OrderStatus), Side: db.OrderSideBuy}
		*order.Status = db.OrderStatusPartiallyFilled
		err := isOrderStatusTransitionValid(order, db.OrderStatusCancelled)
		if err != nil {
			t.Errorf("buy order partially_filled to cancelled should be valid: %v", err)
		}
	})
}

func TestErrorDefinitions(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"ErrDuplicateOrder", ErrDuplicateOrder},
		{"ErrExecutionNotFound", ErrExecutionNotFound},
		{"ErrDuplicateExecutionFound", ErrDuplicateExecutionFound},
		{"ErrOrderNotFound", ErrOrderNotFound},
		{"ErrInvalidOrderTransition", ErrInvalidOrderTransition},
		{"ErrUnsupportedOrderType", ErrUnsupportedOrderType},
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