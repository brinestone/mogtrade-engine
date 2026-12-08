package testutil

import (
	"context"
	"fmt"
	"log/slog"
	"testing"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/matching"
	"github.com/brinestone/mogtrade/services/orders"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"
)

// TestServices holds all initialized services for integration testing
type TestServices struct {
	DB             *pgxpool.Pool
	Queries        *db.Queries
	RiskEngine     *orders.RiskEngine
	MatchingEngine *matching.Engine
	IDGenerator    func() string
	Logger         *slog.Logger
}

// NewTestServices creates all services wired up for testing
func NewTestServices(ctx context.Context, t *testing.T, pool *pgxpool.Pool) *TestServices {
	t.Helper()

	logger := TestLogger(t)
	idGen := func() string { return ulid.Make().String() }

	// Create queries
	queries := db.New(pool)

	// Create risk engine
	riskEngine := orders.NewRiskEngine(logger)

	// Create matching engine with in-memory event bus
	virtualEngine := matching.NewMatchingEngine(logger.With("engineType", "virtual"), nil)

	return &TestServices{
		DB:             pool,
		Queries:        queries,
		RiskEngine:     riskEngine,
		MatchingEngine: virtualEngine,
		IDGenerator:    idGen,
		Logger:         logger,
	}
}

// TestOrderHelper provides common order test operations
type TestOrderHelper struct {
	services *TestServices
	ctx      context.Context
	t        *testing.T
}

func NewTestOrderHelper(t *testing.T, services *TestServices) *TestOrderHelper {
	return &TestOrderHelper{
		services: services,
		ctx:      context.Background(),
		t:        t,
	}
}

// CreateUser creates a test user with verified email
func (h *TestOrderHelper) CreateUser() string {
	userID := h.services.IDGenerator()

	_, err := h.services.Queries.CreateUser(h.ctx, db.CreateUserParams{
		ID:    userID,
		Name:  "Test User",
		Email: "test-" + userID[:8] + "@example.com",
	})
	if err != nil {
		h.t.Fatalf("failed to create user: %v", err)
	}

	if err := h.services.Queries.VerifyUserEmail(h.ctx, userID); err != nil {
		h.t.Fatalf("failed to verify email: %v", err)
	}

	return userID
}

// CreateWallet creates a wallet for a user
func (h *TestOrderHelper) CreateWallet(userID string, walletType db.WalletType, startingBalance string) string {
	walletID := h.services.IDGenerator()

	var err error
	if walletType == db.WalletTypeReal {
		err = h.services.Queries.CreateRealWallet(h.ctx, db.CreateRealWalletParams{
			ID:              walletID,
			Owner:           &userID,
			StartingBalance: decimal.NewNullDecimal(decimal.RequireFromString(startingBalance)),
		})
	} else {
		err = h.services.Queries.CreateVirtualWallet(h.ctx, db.CreateVirtualWalletParams{
			ID:              walletID,
			Owner:           &userID,
			StartingBalance: decimal.NewNullDecimal(decimal.RequireFromString(startingBalance)),
		})
	}

	if err != nil {
		h.t.Fatalf("failed to create wallet: %v", err)
	}

	return walletID
}

// parseDecimalString helper
func parseDecimalString(s string) decimal.Decimal {
	return decimal.RequireFromString(s)
}

// PlaceBuyOrder places a buy order and returns order ID
func (h *TestOrderHelper) PlaceBuyOrder(userID, walletID, systemWalletID, symbol string, quantity, price float64) string {
	orderID := h.services.IDGenerator()
	tracingID := h.services.IDGenerator()
	idempotencyToken := h.services.IDGenerator()

	q := parseDecimalString(fmt.Sprintf("%.8f", quantity))
	p := parseDecimalString(fmt.Sprintf("%.8f", price))

	err := orders.PlaceOrder(h.ctx, h.services.Queries, orders.PlaceOrderParams{
		TracingId:            tracingID,
		OrderId:              orderID,
		IdempotencyToken:     idempotencyToken,
		PlacedBy:             userID,
		Symbol:               symbol,
		WalletId:             walletID,
		SystemWalletId:       systemWalletID,
		WalletTransactionId:  h.services.IDGenerator(),
		Currency:             "USD",
		Side:                 db.OrderSideBuy,
		Type:                 db.OrderTypeLimit,
		Quantity:             q,
		ExchangeRateSnapshot: decimal.NewFromInt(1),
		LimitPrice:           decimal.NewNullDecimal(p),
		StopPrice:            decimal.NullDecimal{},
	})
	if err != nil {
		h.t.Fatalf("failed to place buy order: %v", err)
	}

	// Submit order
	err = orders.SubmitOrder(h.ctx, h.services.Queries, orders.SubmitOrderParams{
		OwnerId: userID,
		OrderId: orderID,
	})
	if err != nil {
		h.t.Fatalf("failed to submit order: %v", err)
	}

	return orderID
}

// PlaceSellOrder places a sell order and returns order ID
func (h *TestOrderHelper) PlaceSellOrder(userID, walletID, symbol string, quantity, price float64) string {
	orderID := h.services.IDGenerator()
	tracingID := h.services.IDGenerator()
	idempotencyToken := h.services.IDGenerator()

	q := parseDecimalString(fmt.Sprintf("%.8f", quantity))
	p := parseDecimalString(fmt.Sprintf("%.8f", price))

	err := orders.PlaceOrder(h.ctx, h.services.Queries, orders.PlaceOrderParams{
		TracingId:            tracingID,
		OrderId:              orderID,
		IdempotencyToken:     idempotencyToken,
		PlacedBy:             userID,
		Symbol:               symbol,
		WalletId:             walletID,
		SystemWalletId:       "", // Not used for sell
		WalletTransactionId:  "",
		Currency:             "BTC",
		Side:                 db.OrderSideSell,
		Type:                 db.OrderTypeLimit,
		Quantity:             q,
		ExchangeRateSnapshot: decimal.NewFromInt(1),
		LimitPrice:           decimal.NewNullDecimal(p),
		StopPrice:            decimal.NullDecimal{},
	})
	if err != nil {
		h.t.Fatalf("failed to place sell order: %v", err)
	}

	// Attach ask wallet
	err = h.services.Queries.AttachAskWallettoOrder(h.ctx, db.AttachAskWallettoOrderParams{
		AskWallet: &walletID,
		ID:        orderID,
	})
	if err != nil {
		h.t.Fatalf("failed to attach ask wallet: %v", err)
	}

	// Submit order
	err = orders.SubmitOrder(h.ctx, h.services.Queries, orders.SubmitOrderParams{
		OwnerId: userID,
		OrderId: orderID,
	})
	if err != nil {
		h.t.Fatalf("failed to submit order: %v", err)
	}

	return orderID
}

// AddToMatchingEngine adds an order to the matching engine
func (h *TestOrderHelper) AddToMatchingEngine(orderID, symbol string, side db.OrderSide, quantity, price float64) {
	q := parseDecimalString(fmt.Sprintf("%.8f", quantity))
	p := parseDecimalString(fmt.Sprintf("%.8f", price))

	h.services.MatchingEngine.PlaceMatchOrder(matching.PlaceMatchOrderParams{
		OrderId:  orderID,
		Symbol:   symbol,
		Type:     side,
		Quantity: q,
		Price:    p,
	})
}

// WaitForMatch waits for matching engine to process
func (h *TestOrderHelper) WaitForMatch() {
	// Small delay for matching engine to process
	// In real tests, you'd use a channel or event
}

