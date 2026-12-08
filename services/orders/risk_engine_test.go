package orders

import (
	"context"
	"log/slog"
	"testing"

	"github.com/shopspring/decimal"
)

func TestRiskCheckResult(t *testing.T) {
	result := RiskCheckResult{
		Approved: true,
		Reason:   "approved",
	}

	if !result.Approved {
		t.Error("Approved should be true")
	}
	if result.Reason != "approved" {
		t.Errorf("Reason mismatch: got %s, expected %s", result.Reason, "approved")
	}

	rejected := RiskCheckResult{
		Approved: false,
		Reason:   "rejected reason",
	}

	if rejected.Approved {
		t.Error("Approved should be false")
	}
	if rejected.Reason != "rejected reason" {
		t.Errorf("Reason mismatch: got %s, expected %s", rejected.Reason, "rejected reason")
	}
}

func TestOrderContext(t *testing.T) {
	ctx := OrderContext{
		Symbol:          "BTC-USD",
		Side:            "buy",
		OrderType:       "limit",
		Quantity:        decimal.NewFromFloat(1.5),
		LimitPrice:      decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		StopPrice:       decimal.NullDecimal{},
		AccountBalance:  decimal.NewFromFloat(100000),
		CurrentAsk:      decimal.NewFromFloat(51000),
		CurrentPosition: decimal.NewFromFloat(0.5),
	}

	if ctx.Symbol != "BTC-USD" {
		t.Errorf("Symbol mismatch")
	}
	if ctx.Side != "buy" {
		t.Errorf("Side mismatch")
	}
	if ctx.OrderType != "limit" {
		t.Errorf("OrderType mismatch")
	}
	if !ctx.Quantity.Equal(decimal.NewFromFloat(1.5)) {
		t.Errorf("Quantity mismatch")
	}
	if !ctx.LimitPrice.Decimal.Equal(decimal.NewFromFloat(50000)) {
		t.Errorf("LimitPrice mismatch")
	}
	if !ctx.AccountBalance.Equal(decimal.NewFromFloat(100000)) {
		t.Errorf("AccountBalance mismatch")
	}
	if !ctx.CurrentAsk.Equal(decimal.NewFromFloat(51000)) {
		t.Errorf("CurrentAsk mismatch")
	}
	if !ctx.CurrentPosition.Equal(decimal.NewFromFloat(0.5)) {
		t.Errorf("CurrentPosition mismatch")
	}
}

func TestRiskEngineValidateOrder(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	engine := NewRiskEngine(logger)

	ctx := context.Background()

	t.Run("all checks pass", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "buy",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(1.0),
			LimitPrice:      decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
			AccountBalance:  decimal.NewFromFloat(100000),
			CurrentAsk:      decimal.NewFromFloat(51000),
			CurrentPosition: decimal.Zero,
		}

		// No checks - should pass
		result := engine.ValidateOrder(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("first check fails", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "buy",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(1000.0), // exceeds velocity max
			LimitPrice:      decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
			AccountBalance:  decimal.NewFromFloat(100000),
			CurrentAsk:      decimal.NewFromFloat(51000),
			CurrentPosition: decimal.Zero,
		}

		velocityCheck := WithVelocityChecking(decimal.NewFromFloat(10), decimal.NewFromFloat(1000000))
		result := engine.ValidateOrder(ctx, orderCtx, velocityCheck)

		if result.Approved {
			t.Error("expected rejected, got approved")
		}
		if result.Reason != "order quantity exceeds maximum allowed limit" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("second check fails", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "buy",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(1.0),
			LimitPrice:      decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
			AccountBalance:  decimal.NewFromFloat(1000), // insufficient for margin
			CurrentAsk:      decimal.NewFromFloat(51000),
			CurrentPosition: decimal.Zero,
		}

		marginCheck := WithMarginChecking()
		velocityCheck := WithVelocityChecking(decimal.NewFromFloat(10), decimal.NewFromFloat(1000000))

		result := engine.ValidateOrder(ctx, orderCtx, velocityCheck, marginCheck)

		if result.Approved {
			t.Error("expected rejected, got approved")
		}
		if result.Reason != "insufficient funds" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})
}

func TestVelocityCheck(t *testing.T) {
	ctx := context.Background()

	t.Run("quantity within limit", func(t *testing.T) {
		check := WithVelocityChecking(decimal.NewFromFloat(10), decimal.NewFromFloat(1000000))

		orderCtx := OrderContext{
			Symbol:     "BTC-USD",
			Side:       "buy",
			OrderType:  "limit",
			Quantity:   decimal.NewFromFloat(5.0),
			LimitPrice: decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("quantity exceeds limit", func(t *testing.T) {
		check := WithVelocityChecking(decimal.NewFromFloat(10), decimal.NewFromFloat(1000000))

		orderCtx := OrderContext{
			Symbol:     "BTC-USD",
			Side:       "buy",
			OrderType:  "limit",
			Quantity:   decimal.NewFromFloat(15.0),
			LimitPrice: decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		}

		result := check.Evaluate(ctx, orderCtx)
		if result.Approved {
			t.Error("expected rejected, got approved")
		}
		if result.Reason != "order quantity exceeds maximum allowed limit" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("notional within limit", func(t *testing.T) {
		check := WithVelocityChecking(decimal.NewFromFloat(100), decimal.NewFromFloat(1000000))

		orderCtx := OrderContext{
			Symbol:     "BTC-USD",
			Side:       "buy",
			OrderType:  "limit",
			Quantity:   decimal.NewFromFloat(10.0),
			LimitPrice: decimal.NewNullDecimal(decimal.NewFromFloat(50000)), // notional = 500000
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("notional exceeds limit", func(t *testing.T) {
		check := WithVelocityChecking(decimal.NewFromFloat(100), decimal.NewFromFloat(100000)) // max notional 100000

		orderCtx := OrderContext{
			Symbol:     "BTC-USD",
			Side:       "buy",
			OrderType:  "limit",
			Quantity:   decimal.NewFromFloat(10.0),
			LimitPrice: decimal.NewNullDecimal(decimal.NewFromFloat(50000)), // notional = 500000
		}

		result := check.Evaluate(ctx, orderCtx)
		if result.Approved {
			t.Error("expected rejected, got approved")
		}
		if result.Reason != "order notional exceeds maximum threshold" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("market order uses current ask for notional", func(t *testing.T) {
		check := WithVelocityChecking(decimal.NewFromFloat(100), decimal.NewFromFloat(1000000))

		orderCtx := OrderContext{
			Symbol:      "BTC-USD",
			Side:        "buy",
			OrderType:   "market",
			Quantity:    decimal.NewFromFloat(10.0),
			CurrentAsk:  decimal.NewFromFloat(50000),
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("unknown order type defaults to zero notional", func(t *testing.T) {
		// Note: db.OrderType.Scan accepts any string value, so unknown types
		// don't cause an error. The switch statement defaults to zero notional.
		check := WithVelocityChecking(decimal.NewFromFloat(100), decimal.NewFromFloat(1000000))

		orderCtx := OrderContext{
			Symbol:     "BTC-USD",
			Side:       "buy",
			OrderType:  "unknown_type",
			Quantity:   decimal.NewFromFloat(1.0),
			LimitPrice: decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		}

		result := check.Evaluate(ctx, orderCtx)
		// Unknown type results in zero notional, which passes the check
		if !result.Approved {
			t.Errorf("expected approved for unknown type (zero notional), got: %s", result.Reason)
		}
	})

	t.Run("name is velocity", func(t *testing.T) {
		check := WithVelocityChecking(decimal.NewFromFloat(10), decimal.NewFromFloat(1000000))
		if check.Name() != "velocity" {
			t.Errorf("expected name 'velocity', got '%s'", check.Name())
		}
	})
}

func TestMarginCheck(t *testing.T) {
	ctx := context.Background()
	check := WithMarginChecking()

	t.Run("sell order always passes", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:         "BTC-USD",
			Side:           "sell",
			OrderType:      "limit",
			Quantity:       decimal.NewFromFloat(100.0),
			LimitPrice:     decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
			AccountBalance: decimal.Zero, // even with zero balance, sell should pass
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("sell order should be approved: %s", result.Reason)
		}
	})

	t.Run("buy limit order with sufficient balance", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:         "BTC-USD",
			Side:           "buy",
			OrderType:      "limit",
			Quantity:       decimal.NewFromFloat(1.0),
			LimitPrice:     decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
			AccountBalance: decimal.NewFromFloat(100000), // enough for 50000
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("buy limit order with insufficient balance", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:         "BTC-USD",
			Side:           "buy",
			OrderType:      "limit",
			Quantity:       decimal.NewFromFloat(1.0),
			LimitPrice:     decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
			AccountBalance: decimal.NewFromFloat(10000), // not enough for 50000
		}

		result := check.Evaluate(ctx, orderCtx)
		if result.Approved {
			t.Error("expected rejected for insufficient funds")
		}
		if result.Reason != "insufficient funds" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("buy market order uses current ask", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:        "BTC-USD",
			Side:          "buy",
			OrderType:     "market",
			Quantity:      decimal.NewFromFloat(1.0),
			CurrentAsk:    decimal.NewFromFloat(50000),
			AccountBalance: decimal.NewFromFloat(60000), // enough for 50000
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("buy market order with insufficient balance", func(t *testing.T) {
		orderCtx := OrderContext{
			Symbol:         "BTC-USD",
			Side:           "buy",
			OrderType:      "market",
			Quantity:       decimal.NewFromFloat(1.0),
			CurrentAsk:     decimal.NewFromFloat(50000),
			AccountBalance: decimal.NewFromFloat(10000), // not enough
		}

		result := check.Evaluate(ctx, orderCtx)
		if result.Approved {
			t.Error("expected rejected for insufficient funds")
		}
		if result.Reason != "insufficient funds" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("unknown order side treated as non-buy", func(t *testing.T) {
		// Note: db.OrderSide.Scan accepts any string. Unknown side != "buy" so it passes
		orderCtx := OrderContext{
			Symbol:         "BTC-USD",
			Side:           "unknown",
			OrderType:      "limit",
			Quantity:       decimal.NewFromFloat(1.0),
			LimitPrice:     decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
			AccountBalance: decimal.NewFromFloat(100000),
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("unknown side treated as non-buy, should pass: %s", result.Reason)
		}
	})

	t.Run("name is margin", func(t *testing.T) {
		if check.Name() != "margin" {
			t.Errorf("expected name 'margin', got '%s'", check.Name())
		}
	})
}

func TestPositionCheck(t *testing.T) {
	ctx := context.Background()

	t.Run("buy order within position limit", func(t *testing.T) {
		check := WithPositionChecking(
			map[string]decimal.Decimal{"BTC-USD": decimal.NewFromFloat(10)},
			decimal.NewFromFloat(5),
		)

		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "buy",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(3.0),
			CurrentPosition: decimal.NewFromFloat(2.0), // current position 2, adding 3 = 5 <= 10
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("buy order exceeds position limit", func(t *testing.T) {
		check := WithPositionChecking(
			map[string]decimal.Decimal{"BTC-USD": decimal.NewFromFloat(5)},
			decimal.NewFromFloat(5),
		)

		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "buy",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(4.0),
			CurrentPosition: decimal.NewFromFloat(2.0), // current 2, adding 4 = 6 > 5
		}

		result := check.Evaluate(ctx, orderCtx)
		if result.Approved {
			t.Error("expected rejected for exceeding position limit")
		}
		if result.Reason != "order would exceed maximum allowed position limit for BTC-USD" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("sell order reduces position", func(t *testing.T) {
		check := WithPositionChecking(
			map[string]decimal.Decimal{"BTC-USD": decimal.NewFromFloat(5)},
			decimal.NewFromFloat(5),
		)

		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "sell",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(3.0),
			CurrentPosition: decimal.NewFromFloat(2.0), // current 2, selling 3 = -1, abs = 1 <= 5
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("sell order exceeds position limit in negative", func(t *testing.T) {
		check := WithPositionChecking(
			map[string]decimal.Decimal{"BTC-USD": decimal.NewFromFloat(5)},
			decimal.NewFromFloat(5),
		)

		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "sell",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(10.0),
			CurrentPosition: decimal.NewFromFloat(2.0), // current 2, selling 10 = -8, abs = 8 > 5
		}

		result := check.Evaluate(ctx, orderCtx)
		if result.Approved {
			t.Error("expected rejected for exceeding position limit")
		}
		if result.Reason != "order would exceed maximum allowed position limit for BTC-USD" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("symbol not in map uses default", func(t *testing.T) {
		check := WithPositionChecking(
			map[string]decimal.Decimal{"BTC-USD": decimal.NewFromFloat(10)},
			decimal.NewFromFloat(5), // default for unknown symbols
		)

		orderCtx := OrderContext{
			Symbol:          "ETH-USD", // not in map
			Side:            "buy",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(3.0),
			CurrentPosition: decimal.Zero,
		}

		result := check.Evaluate(ctx, orderCtx)
		if !result.Approved {
			t.Errorf("expected approved, got rejected: %s", result.Reason)
		}
	})

	t.Run("symbol not in map exceeds default", func(t *testing.T) {
		check := WithPositionChecking(
			map[string]decimal.Decimal{"BTC-USD": decimal.NewFromFloat(10)},
			decimal.NewFromFloat(2), // default for unknown symbols
		)

		orderCtx := OrderContext{
			Symbol:          "ETH-USD", // not in map
			Side:            "buy",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(3.0),
			CurrentPosition: decimal.Zero,
		}

		result := check.Evaluate(ctx, orderCtx)
		if result.Approved {
			t.Error("expected rejected for exceeding default position limit")
		}
		if result.Reason != "order would exceed maximum allowed position limit for ETH-USD" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("unknown order side treated as buy", func(t *testing.T) {
		// Note: db.OrderSide.Scan accepts any string. Unknown side != "sell" so treated as buy
		check := WithPositionChecking(
			map[string]decimal.Decimal{},
			decimal.NewFromFloat(5),
		)

		orderCtx := OrderContext{
			Symbol:          "BTC-USD",
			Side:            "unknown",
			OrderType:       "limit",
			Quantity:        decimal.NewFromFloat(1.0),
			CurrentPosition: decimal.Zero,
		}

		result := check.Evaluate(ctx, orderCtx)
		// Unknown side is treated as buy (not sell), so quantity is positive
		if !result.Approved {
			t.Errorf("expected approved for unknown side (treated as buy): %s", result.Reason)
		}
	})

	t.Run("name is position", func(t *testing.T) {
		check := WithPositionChecking(map[string]decimal.Decimal{}, decimal.Zero)
		if check.Name() != "position" {
			t.Errorf("expected name 'position', got '%s'", check.Name())
		}
	})
}

func TestNewRiskEngine(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	engine := NewRiskEngine(logger)

	if engine == nil {
		t.Fatal("NewRiskEngine should not return nil")
	}
	if engine.Logger == nil {
		t.Error("RiskEngine.Logger should not be nil")
	}
}

func TestRiskEngineWithMultipleChecks(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	engine := NewRiskEngine(logger)
	ctx := context.Background()

	orderCtx := OrderContext{
		Symbol:          "BTC-USD",
		Side:            "buy",
		OrderType:       "limit",
		Quantity:        decimal.NewFromFloat(1.0),
		LimitPrice:      decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		AccountBalance:  decimal.NewFromFloat(100000),
		CurrentAsk:      decimal.NewFromFloat(51000),
		CurrentPosition: decimal.Zero,
	}

	velocityCheck := WithVelocityChecking(decimal.NewFromFloat(10), decimal.NewFromFloat(1000000))
	marginCheck := WithMarginChecking()
	positionCheck := WithPositionChecking(map[string]decimal.Decimal{"BTC-USD": decimal.NewFromFloat(5)}, decimal.NewFromFloat(5))

	// All pass
	result := engine.ValidateOrder(ctx, orderCtx, velocityCheck, marginCheck, positionCheck)
	if !result.Approved {
		t.Errorf("all checks should pass: %s", result.Reason)
	}

	// Position check fails
	orderCtx2 := OrderContext{
		Symbol:          "BTC-USD",
		Side:            "buy",
		OrderType:       "limit",
		Quantity:        decimal.NewFromFloat(10.0), // exceeds position limit of 5
		LimitPrice:      decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		AccountBalance:  decimal.NewFromFloat(1000000),
		CurrentAsk:      decimal.NewFromFloat(51000),
		CurrentPosition: decimal.Zero,
	}

	result = engine.ValidateOrder(ctx, orderCtx2, velocityCheck, marginCheck, positionCheck)
	if result.Approved {
		t.Error("position check should fail")
	}
	if result.Reason != "order would exceed maximum allowed position limit for BTC-USD" {
		t.Errorf("unexpected reason: %s", result.Reason)
	}
}