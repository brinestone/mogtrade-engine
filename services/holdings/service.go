package holdings

import (
	"context"
	"errors"
	"fmt"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"
)

var (
	ErrHoldingNotFound     = errors.New("holding not found")
	ErrInsufficientHolding = errors.New("insufficient holding quantity")
)

type UpdateOnBuyFillParams struct {
	Symbol        string
	Asset         string
	QuoteCurrency string
	Quantity      decimal.Decimal
	Price         decimal.Decimal
	ExchangeRate  decimal.Decimal
}

type UpdateOnSellFillParams struct {
	Symbol       string
	Quantity     decimal.Decimal
	Price        decimal.Decimal
	ExchangeRate decimal.Decimal
}

func UpdateOnBuyFill(ctx context.Context, q *db.Queries, userID string, params UpdateOnBuyFillParams) error {
	// Try to update existing holding
	_, err := q.GetHolding(ctx, db.GetHoldingParams{
		UserID: userID,
		Symbol: params.Symbol,
	})
	
	if err == nil {
		// Holding exists - update with weighted average cost
		costBasis := params.Quantity.Mul(params.Price).Mul(params.ExchangeRate)
		_, err = q.UpdateHoldingOnBuy(ctx, db.UpdateHoldingOnBuyParams{
			Column1: params.Quantity,
			Column2: costBasis,
			Column3: userID,
			Column4: params.Symbol,
		})
		return err
	}
	
	// Create new holding
	costBasis := params.Quantity.Mul(params.Price).Mul(params.ExchangeRate)
	_, err = q.CreateHolding(ctx, db.CreateHoldingParams{
		ID:                  ulid.Make().String(),
		UserID:              userID,
		Symbol:              params.Symbol,
		Asset:               params.Asset,
		QuoteCurrency:       params.QuoteCurrency,
		Quantity:            params.Quantity,
		AverageCostBasis:    params.Price,
		TotalCostBasis:      costBasis,
		RealizedPnl:         decimal.Zero,
	})
	return err
}

func UpdateOnSellFill(ctx context.Context, q *db.Queries, userID string, params UpdateOnSellFillParams) error {
	// Get current holding
	_, err := q.GetHolding(ctx, db.GetHoldingParams{
		UserID: userID,
		Symbol: params.Symbol,
	})
	if err != nil {
		return fmt.Errorf("%w: %s", ErrHoldingNotFound, params.Symbol)
	}
	
	proceeds := params.Quantity.Mul(params.Price).Mul(params.ExchangeRate)
	_, err = q.UpdateHoldingOnSell(ctx, db.UpdateHoldingOnSellParams{
		Column1: params.Quantity,
		Column2: proceeds,
		Column3: userID,
		Column4: params.Symbol,
	})
	
	return err
}

func GetHolding(ctx context.Context, q *db.Queries, userID, symbol string) (db.Holding, error) {
	return q.GetHolding(ctx, db.GetHoldingParams{
		UserID: userID,
		Symbol: symbol,
	})
}

func ListHoldings(ctx context.Context, q *db.Queries, userID string) ([]db.Holding, error) {
	return q.ListHoldings(ctx, userID)
}

func GetPortfolio(ctx context.Context, q *db.Queries, userID string) ([]db.GetHoldingsWithPricesRow, error) {
	return q.GetHoldingsWithPrices(ctx, userID)
}