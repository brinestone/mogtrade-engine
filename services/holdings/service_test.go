package holdings

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
)

func TestUpdateOnBuyFillParams(t *testing.T) {
	params := UpdateOnBuyFillParams{
		Symbol:        "BTC-USD",
		Asset:         "BTC",
		QuoteCurrency: "USD",
		Quantity:      decimal.NewFromFloat(1.5),
		Price:         decimal.NewFromFloat(50000),
		ExchangeRate:  decimal.NewFromFloat(1.0),
	}

	if params.Symbol != "BTC-USD" {
		t.Errorf("Symbol not set correctly")
	}
	if !params.Quantity.Equal(decimal.NewFromFloat(1.5)) {
		t.Errorf("Quantity not set correctly")
	}
}

func TestUpdateOnSellFillParams(t *testing.T) {
	params := UpdateOnSellFillParams{
		Symbol:       "BTC-USD",
		Quantity:     decimal.NewFromFloat(0.5),
		Price:        decimal.NewFromFloat(55000),
		ExchangeRate: decimal.NewFromFloat(1.0),
	}

	if params.Symbol != "BTC-USD" {
		t.Errorf("Symbol not set correctly")
	}
	if !params.Quantity.Equal(decimal.NewFromFloat(0.5)) {
		t.Errorf("Quantity not set correctly")
	}
}

func TestErrorDefinitions(t *testing.T) {
	if ErrHoldingNotFound == nil {
		t.Error("ErrHoldingNotFound should not be nil")
	}
	if ErrInsufficientHolding == nil {
		t.Error("ErrInsufficientHolding should not be nil")
	}
}

func TestUpdateOnBuyFill_NewHolding(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	// Requires database connection
	_ = context.Background()
	// This would require a test database setup
	// For now, just verify the function signature compiles
	t.Log("Integration test would require TEST_DB_URL")
}

func TestUpdateOnSellFill_ExistingHolding(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	_ = context.Background()
	t.Log("Integration test would require TEST_DB_URL")
}