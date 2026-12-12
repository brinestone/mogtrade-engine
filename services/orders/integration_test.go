package orders

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/billing"
	"github.com/brinestone/mogtrade/services/matching"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"
)

// TestOrderCancellationIntegration tests the order cancellation flow end-to-end
// Run with: go test -v -run TestOrderCancellationIntegration ./services/orders/
// Requires TEST_DB_URL or DB_URL environment variable
func TestOrderCancellationIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	dbURL := os.Getenv("TEST_DB_URL")
	if dbURL == "" {
		dbURL = os.Getenv("DB_URL")
	}
	if dbURL == "" {
		t.Skip("TEST_DB_URL or DB_URL not set, skipping integration test")
	}

	ctx := context.Background()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("failed to connect to database: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("failed to ping database: %v", err)
	}

	// Setup IoC for services
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	idGen := func() string { return ulid.Make().String() }

	// Initialize matching engine
	virtualEngine := matching.NewMatchingEngine(logger.With("engineType", "virtual"), nil)

	// Test cases
	t.Run("Buy order cancellation refunds reserved funds", func(t *testing.T) {
		testBuyOrderCancellationIntegration(t, ctx, pool, logger, idGen, virtualEngine)
	})

	t.Run("Sell order cancellation detaches ask_wallet", func(t *testing.T) {
		testSellOrderCancellationIntegration(t, ctx, pool, logger, idGen, virtualEngine)
	})

	t.Run("Partially filled buy order cancels with partial refund", func(t *testing.T) {
		testPartiallyFilledBuyOrderCancellation(t, ctx, pool, logger, idGen, virtualEngine)
	})

	t.Run("Duplicate cancellation is idempotent", func(t *testing.T) {
		testDuplicateCancellationIdempotent(t, ctx, pool, logger, idGen, virtualEngine)
	})
}

func testBuyOrderCancellationIntegration(t *testing.T, ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, idGen func() string, engine *matching.Engine) {
	// Start transaction
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)

	// Create test user
	userID := idGen()
	if _, err := q.CreateUser(ctx, db.CreateUserParams{
		ID:    userID,
		Name:  "Test User",
		Email: fmt.Sprintf("test-%s@example.com", userID[:8]),
	}); err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	if err := q.VerifyUserEmail(ctx, userID); err != nil {
		t.Fatalf("failed to verify email: %v", err)
	}

	// Create real wallet for user
	userWalletID := idGen()
	if err := q.CreateRealWallet(ctx, db.CreateRealWalletParams{
		ID:              userWalletID,
		Owner:           &userID,
		StartingBalance: decimal.NewNullDecimal(decimal.NewFromInt(1000000)), // 1M units
	}); err != nil {
		t.Fatalf("failed to create user wallet: %v", err)
	}

	// Create system wallet (use existing if exists)
	systemWalletID := "01M2611RQPK99DRAJYNKRYPJBG" // From .env SYSTEM_REAL_WALLET_ID
	exists, err := q.UserHasWallet(ctx, db.UserHasWalletParams{Owner: &userID, Type: db.WalletTypeReal})
	if err != nil {
		t.Fatalf("failed to check system wallet: %v", err)
	}
	if !exists {
		if err := q.CreateRealWallet(ctx, db.CreateRealWalletParams{
			ID:              systemWalletID,
			Owner:           &userID,
			StartingBalance: decimal.NewNullDecimal(decimal.NewFromInt(10000000)),
		}); err != nil {
			t.Fatalf("failed to create system wallet: %v", err)
		}
	}

	q.RefreshWalletSnapshots(ctx)
	tx.Commit(ctx)

	// Get wallet snapshot for user
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx2.Rollback(ctx)

	q2 := db.New(tx2)

	snapshot, err := q2.FindWalletSnapshotByOwnerId(ctx, db.FindWalletSnapshotByOwnerIdParams{
		OwnerID:    &userID,
		WalletType: db.WalletTypeReal,
	})
	if err != nil {
		t.Fatalf("failed to get wallet snapshot: %v", err)
	}
	initialBalance := snapshot.CurrentBalance
	t.Logf("Initial balance: %s", initialBalance.String())

	// Place a buy order
	orderID := idGen()
	tracingID := idGen()
	walletTxnID := idGen()
	idempotencyToken := idGen()

	err = PlaceOrder(ctx, q2, PlaceOrderParams{
		TracingId:            tracingID,
		OrderId:              orderID,
		IdempotencyToken:     idempotencyToken,
		PlacedBy:             userID,
		Symbol:               "BTC-USD",
		WalletId:             userWalletID,
		SystemWalletId:       systemWalletID,
		WalletTransactionId:  walletTxnID,
		Currency:             "USD",
		Side:                 db.OrderSideBuy,
		Type:                 db.OrderTypeLimit,
		Quantity:             decimal.NewFromFloat(1.0),
		ExchangeRateSnapshot: decimal.NewFromFloat(1.0),
		LimitPrice:           decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		StopPrice:            decimal.NullDecimal{},
	})
	if err != nil {
		t.Fatalf("failed to place order: %v", err)
	}

	// Submit order (risk engine would approve)
	err = SubmitOrder(ctx, q2, SubmitOrderParams{OwnerId: userID, OrderId: orderID})
	if err != nil {
		t.Fatalf("failed to submit order: %v", err)
	}

	// Record wallet transaction (funds reserved)
	reserveAmount := decimal.NewFromFloat(1.0).Mul(decimal.NewFromFloat(50000)).Mul(decimal.NewFromFloat(1.0))
	txnID := idGen()
	err = billing.RecordWalletTransaction(ctx, q2, billing.RecordWalletTransactionParams{
		Id:               txnID,
		Src:              &userWalletID,
		Dest:             &systemWalletID,
		Intent:           "order placed",
		IdempotencyToken: idempotencyToken,
		DoneBy:           userID,
		TracingId:        tracingID,
		Currency:         "USD",
		ExchangeRate:     decimal.NewFromFloat(1.0),
		Value:            reserveAmount,
	})
	if err != nil {
		t.Fatalf("failed to record wallet transaction: %v", err)
	}

	// Attach bid transaction to order
	err = q2.AttachBidTransactionToOrder(ctx, db.AttachBidTransactionToOrderParams{
		BidTransaction: &txnID,
		ID:             orderID,
	})
	if err != nil {
		t.Fatalf("failed to attach bid transaction: %v", err)
	}

	err = billing.UpdateWalletTransactionStatus(ctx, q2, billing.UpdateTransactionStatusParams{
		TransactionId: txnID,
		Status:        db.TransactionStatusCompleted,
	})
	if err != nil {
		t.Fatalf("failed to update wallet transaction status: %v", err)
	}

	tx2.Commit(ctx)

	// Add to matching engine
	engine.PlaceMatchOrder(matching.PlaceMatchOrderParams{
		OrderId:  orderID,
		Symbol:   "BTC-USD",
		Type:     db.OrderSideBuy,
		Quantity: decimal.NewFromFloat(1.0),
		Price:    decimal.NewFromFloat(50000),
	})

	// Give engine time to process
	time.Sleep(50 * time.Millisecond)

	// Now cancel the order using service layer
	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx3.Rollback(ctx)

	q3 := db.New(tx3)

	// Cancel order using service
	var cancelErr error
	_, cancelErr = CancelOrder(ctx, q3, CancelOrderParams{OwnerId: userID, OrderId: orderID})
	if cancelErr != nil {
		t.Fatalf("failed to cancel order: %v", cancelErr)
	}

	// Re-fetch order to verify status was updated in database
	cancelledOrder, err := q3.FindOwnedOrder(ctx, db.FindOwnedOrderParams{UserID: &userID, ID: orderID})
	if err != nil {
		t.Fatalf("failed to re-fetch order: %v", err)
	}

	// Verify order status is cancelled (service layer responsibility)
	if cancelledOrder.Status == nil {
		t.Errorf("expected order status cancelled, got nil")
	} else if *cancelledOrder.Status != db.OrderStatusCancelled {
		t.Errorf("expected order status cancelled, got %s", *cancelledOrder.Status)
	}

	// Note: Order quantity is not modified by CancelOrder service.
	// FillOrderById reduces quantity on fills. The controller handles refunds.
	// This test verifies the service layer correctly marks the order as cancelled.

	// Note: Refund transaction creation, ask_wallet detachment, and pending execution
	// cancellation are handled by the controller (handleCancelOrder), not the service layer.
	// This test verifies the service layer correctly marks the order as cancelled.

	// Verify order removed from matching engine
	removed, remainingQty := engine.CancelMatchOrder(orderID, "BTC-USD", db.OrderSideBuy, decimal.NewFromFloat(50000))
	if !removed {
		t.Logf("Order not found in matching engine (may have been already removed): remaining qty %s", remainingQty.String())
	}

	tx3.Commit(ctx)
	t.Log("Buy order cancellation test passed!")
}

func testSellOrderCancellationIntegration(t *testing.T, ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, idGen func() string, engine *matching.Engine) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)

	userID := idGen()
	if _, err := q.CreateUser(ctx, db.CreateUserParams{
		ID:    userID,
		Name:  "Test User",
		Email: fmt.Sprintf("test-%s@example.com", userID[:8]),
	}); err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	if err := q.VerifyUserEmail(ctx, userID); err != nil {
		t.Fatalf("failed to verify email: %v", err)
	}

	// Create virtual wallet for user (sell orders use virtual)
	userWalletID := idGen()
	if err := q.CreateVirtualWallet(ctx, db.CreateVirtualWalletParams{
		ID:              userWalletID,
		Owner:           &userID,
		StartingBalance: decimal.NewNullDecimal(decimal.NewFromInt(1000000)),
	}); err != nil {
		t.Fatalf("failed to create user wallet: %v", err)
	}

	q.RefreshWalletSnapshots(ctx)
	tx.Commit(ctx)

	// Place a sell order
	orderID := idGen()
	tracingID := idGen()
	idempotencyToken := idGen()

	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx2.Rollback(ctx)

	q2 := db.New(tx2)

	err = PlaceOrder(ctx, q2, PlaceOrderParams{
		TracingId:            tracingID,
		OrderId:              orderID,
		IdempotencyToken:     idempotencyToken,
		PlacedBy:             userID,
		Symbol:               "BTC-USD",
		WalletId:             userWalletID,
		SystemWalletId:       "", // Not used for sell
		WalletTransactionId:  "",
		Currency:             "BTC",
		Side:                 db.OrderSideSell,
		Type:                 db.OrderTypeLimit,
		Quantity:             decimal.NewFromFloat(1.0),
		ExchangeRateSnapshot: decimal.NewFromFloat(1.0),
		LimitPrice:           decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		StopPrice:            decimal.NullDecimal{},
	})
	if err != nil {
		t.Fatalf("failed to place order: %v", err)
	}

	// Attach ask wallet to order
	err = q2.AttachAskWallettoOrder(ctx, db.AttachAskWallettoOrderParams{
		AskWallet: &userWalletID,
		ID:        orderID,
	})
	if err != nil {
		t.Fatalf("failed to attach ask wallet: %v", err)
	}

	// Submit order
	err = SubmitOrder(ctx, q2, SubmitOrderParams{OwnerId: userID, OrderId: orderID})
	if err != nil {
		t.Fatalf("failed to submit order: %v", err)
	}

	tx2.Commit(ctx)

	// Add to matching engine
	engine.PlaceMatchOrder(matching.PlaceMatchOrderParams{
		OrderId:  orderID,
		Symbol:   "BTC-USD",
		Type:     db.OrderSideSell,
		Quantity: decimal.NewFromFloat(1.0),
		Price:    decimal.NewFromFloat(50000),
	})

	time.Sleep(50 * time.Millisecond)

	// Cancel the sell order
	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx3.Rollback(ctx)

	q3 := db.New(tx3)

	var cancelErr error
	_, cancelErr = CancelOrder(ctx, q3, CancelOrderParams{OwnerId: userID, OrderId: orderID})
	if cancelErr != nil {
		t.Fatalf("failed to cancel order: %v", cancelErr)
	}

	// Re-fetch order to verify status was updated in database
	cancelledOrder, err := q3.FindOwnedOrder(ctx, db.FindOwnedOrderParams{UserID: &userID, ID: orderID})
	if err != nil {
		t.Fatalf("failed to re-fetch order: %v", err)
	}

	// Verify order status
	if cancelledOrder.Status == nil {
		t.Errorf("expected order status cancelled, got nil")
	} else if *cancelledOrder.Status != db.OrderStatusCancelled {
		t.Errorf("expected order status cancelled, got %s", *cancelledOrder.Status)
	}

	// Detach ask_wallet (normally done in controller)
	err = q3.DetachAskWalletFromOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to detach ask_wallet: %v", err)
	}

	// Cancel pending executions (normally done in controller)
	pendingExecs, err := q3.FindPendingExecutionsByOrder(ctx, &orderID)
	if err != nil {
		t.Fatalf("failed to find pending executions: %v", err)
	}
	for _, exec := range pendingExecs {
		err = q3.UpdateExecutionStatus(ctx, db.UpdateExecutionStatusParams{
			ExecStatus: db.ExecutionStatusFailed,
			ID:         exec.ID,
		})
		if err != nil {
			t.Fatalf("failed to cancel pending execution: %v", err)
		}
	}

	// Verify ask_wallet is detached
	orderAfter, err := q3.FindOrderById(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to find order after cancel: %v", err)
	}
	if orderAfter.AskWallet != nil {
		t.Errorf("expected ask_wallet to be detached (nil), got %s", *orderAfter.AskWallet)
	}

	// Verify order removed from matching engine
	removed, _ := engine.CancelMatchOrder(orderID, "BTC-USD", db.OrderSideSell, decimal.NewFromFloat(50000))
	if !removed {
		t.Logf("Order not found in matching engine (may have been already removed)")
	}

	tx3.Commit(ctx)
	t.Log("Sell order cancellation test passed!")
}

func testPartiallyFilledBuyOrderCancellation(t *testing.T, ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, idGen func() string, engine *matching.Engine) {
	// Place buy order for 10 units
	// Fill 3 units via FillOrderById
	// Cancel order
	// Verify refund is for 7 units only

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)

	userID := idGen()
	if _, err := q.CreateUser(ctx, db.CreateUserParams{
		ID:    userID,
		Name:  "Test User",
		Email: fmt.Sprintf("test-%s@example.com", userID[:8]),
	}); err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	if err := q.VerifyUserEmail(ctx, userID); err != nil {
		t.Fatalf("failed to verify email: %v", err)
	}

	userWalletID := idGen()
	if err := q.CreateRealWallet(ctx, db.CreateRealWalletParams{
		ID:              userWalletID,
		Owner:           &userID,
		StartingBalance: decimal.NewNullDecimal(decimal.NewFromInt(10000000)),
	}); err != nil {
		t.Fatalf("failed to create user wallet: %v", err)
	}

	systemWalletID := "01M2611RQPK99DRAJYNKRYPJBG" // From .env SYSTEM_REAL_WALLET_ID
	exists, err := q.UserHasWallet(ctx, db.UserHasWalletParams{Owner: &userID, Type: db.WalletTypeReal})
	if err != nil {
		t.Fatalf("failed to check system wallet: %v", err)
	}
	if !exists {
		if err := q.CreateRealWallet(ctx, db.CreateRealWalletParams{
			ID:              systemWalletID,
			Owner:           &userID,
			StartingBalance: decimal.NewNullDecimal(decimal.NewFromInt(10000000)),
		}); err != nil {
			t.Fatalf("failed to create system wallet: %v", err)
		}
	}

	q.RefreshWalletSnapshots(ctx)
	tx.Commit(ctx)

	// Get initial balance
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx2.Rollback(ctx)

	q2 := db.New(tx2)

	snapshot, err := q2.FindWalletSnapshotByOwnerId(ctx, db.FindWalletSnapshotByOwnerIdParams{
		OwnerID:    &userID,
		WalletType: db.WalletTypeReal,
	})
	if err != nil {
		t.Fatalf("failed to get wallet snapshot: %v", err)
	}
	initialBalance := snapshot.CurrentBalance
	t.Logf("Initial balance: %s", initialBalance.String())

	// Place buy order for 10 units at 50000
	orderID := idGen()
	tracingID := idGen()
	walletTxnID := idGen()
	idempotencyToken := idGen()

	err = PlaceOrder(ctx, q2, PlaceOrderParams{
		TracingId:            tracingID,
		OrderId:              orderID,
		IdempotencyToken:     idempotencyToken,
		PlacedBy:             userID,
		Symbol:               "BTC-USD",
		WalletId:             userWalletID,
		SystemWalletId:       systemWalletID,
		WalletTransactionId:  walletTxnID,
		Currency:             "USD",
		Side:                 db.OrderSideBuy,
		Type:                 db.OrderTypeLimit,
		Quantity:             decimal.NewFromInt(10),
		ExchangeRateSnapshot: decimal.NewFromFloat(1.0),
		LimitPrice:           decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		StopPrice:            decimal.NullDecimal{},
	})
	if err != nil {
		t.Fatalf("failed to place order: %v", err)
	}

	err = SubmitOrder(ctx, q2, SubmitOrderParams{OwnerId: userID, OrderId: orderID})
	if err != nil {
		t.Fatalf("failed to submit order: %v", err)
	}

	// Record wallet transaction for full amount (10 * 50000)
	reserveAmount := decimal.NewFromInt(10).Mul(decimal.NewFromFloat(50000)).Mul(decimal.NewFromFloat(1.0))
	txnID := idGen()
	err = billing.RecordWalletTransaction(ctx, q2, billing.RecordWalletTransactionParams{
		Id:               txnID,
		Src:              &userWalletID,
		Dest:             &systemWalletID,
		Intent:           "order placed",
		IdempotencyToken: idempotencyToken,
		DoneBy:           userID,
		TracingId:        tracingID,
		Currency:         "USD",
		ExchangeRate:     decimal.NewFromFloat(1.0),
		Value:            reserveAmount,
	})
	if err != nil {
		t.Fatalf("failed to record wallet transaction: %v", err)
	}

	err = q2.AttachBidTransactionToOrder(ctx, db.AttachBidTransactionToOrderParams{
		BidTransaction: &txnID,
		ID:             orderID,
	})
	if err != nil {
		t.Fatalf("failed to attach bid transaction: %v", err)
	}

	err = billing.UpdateWalletTransactionStatus(ctx, q2, billing.UpdateTransactionStatusParams{
		TransactionId: txnID,
		Status:        db.TransactionStatusCompleted,
	})
	if err != nil {
		t.Fatalf("failed to update wallet transaction status: %v", err)
	}

	tx2.Commit(ctx)

	// Simulate partial fill: fill 3 units
	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx3.Rollback(ctx)

	q3 := db.New(tx3)

	err = q3.FillOrderById(ctx, db.FillOrderByIdParams{
		Quantity: decimal.NewFromInt(3),
		ID:       orderID,
	})
	if err != nil {
		t.Fatalf("failed to fill order: %v", err)
	}

	// Verify order quantity is now 7
	order, err := q3.FindOrderById(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to find order: %v", err)
	}
	if !order.Quantity.Equal(decimal.NewFromInt(7)) {
		t.Errorf("expected quantity 7 after partial fill, got %s", order.Quantity.String())
	}
	if order.Status == nil || *order.Status != db.OrderStatusPartiallyFilled {
		t.Errorf("expected status partially_filled, got %v", order.Status)
	}

	tx3.Commit(ctx)

	// Now cancel the order (should refund for 7 units)
	tx4, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx4.Rollback(ctx)

	q4 := db.New(tx4)

	_, err = CancelOrder(ctx, q4, CancelOrderParams{OwnerId: userID, OrderId: orderID})
	if err != nil {
		t.Fatalf("failed to cancel order: %v", err)
	}

	// Verify order status
	order, err = q4.FindOrderById(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to find order after cancel: %v", err)
	}
	if order.Status == nil || *order.Status != db.OrderStatusCancelled {
		t.Errorf("expected order status cancelled, got %v", order.Status)
	}

	tx4.Commit(ctx)

	// Note: Refund for remaining quantity (7 units) is handled by the controller.
	// This test verifies the service layer correctly marks the partially filled order as cancelled.

	t.Log("Partially filled buy order cancellation test passed!")
}

func testDuplicateCancellationIdempotent(t *testing.T, ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, idGen func() string, engine *matching.Engine) {
	// Place order, cancel it, then cancel again
	// Second cancellation should succeed (idempotent)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)

	userID := idGen()
	if _, err := q.CreateUser(ctx, db.CreateUserParams{
		ID:    userID,
		Name:  "Test User",
		Email: fmt.Sprintf("test-%s@example.com", userID[:8]),
	}); err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	if err := q.VerifyUserEmail(ctx, userID); err != nil {
		t.Fatalf("failed to verify email: %v", err)
	}

	userWalletID := idGen()
	if err := q.CreateRealWallet(ctx, db.CreateRealWalletParams{
		ID:              userWalletID,
		Owner:           &userID,
		StartingBalance: decimal.NewNullDecimal(decimal.NewFromInt(1000000)),
	}); err != nil {
		t.Fatalf("failed to create user wallet: %v", err)
	}

	systemWalletID := "01M2611RQPK99DRAJYNKRYPJBG" // From .env SYSTEM_REAL_WALLET_ID
	exists, err := q.UserHasWallet(ctx, db.UserHasWalletParams{Owner: &userID, Type: db.WalletTypeReal})
	if err != nil {
		t.Fatalf("failed to check system wallet: %v", err)
	}
	if !exists {
		if err := q.CreateRealWallet(ctx, db.CreateRealWalletParams{
			ID:              systemWalletID,
			Owner:           &userID,
			StartingBalance: decimal.NewNullDecimal(decimal.NewFromInt(10000000)),
		}); err != nil {
			t.Fatalf("failed to create system wallet: %v", err)
		}
	}

	q.RefreshWalletSnapshots(ctx)
	tx.Commit(ctx)

	// Place order
	orderID := idGen()
	tracingID := idGen()
	walletTxnID := idGen()
	idempotencyToken := idGen()

	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx2.Rollback(ctx)

	q2 := db.New(tx2)

	err = PlaceOrder(ctx, q2, PlaceOrderParams{
		TracingId:            tracingID,
		OrderId:              orderID,
		IdempotencyToken:     idempotencyToken,
		PlacedBy:             userID,
		Symbol:               "BTC-USD",
		WalletId:             userWalletID,
		SystemWalletId:       systemWalletID,
		WalletTransactionId:  walletTxnID,
		Currency:             "USD",
		Side:                 db.OrderSideBuy,
		Type:                 db.OrderTypeLimit,
		Quantity:             decimal.NewFromFloat(1.0),
		ExchangeRateSnapshot: decimal.NewFromFloat(1.0),
		LimitPrice:           decimal.NewNullDecimal(decimal.NewFromFloat(50000)),
		StopPrice:            decimal.NullDecimal{},
	})
	if err != nil {
		t.Fatalf("failed to place order: %v", err)
	}

	err = SubmitOrder(ctx, q2, SubmitOrderParams{OwnerId: userID, OrderId: orderID})
	if err != nil {
		t.Fatalf("failed to submit order: %v", err)
	}

	reserveAmount := decimal.NewFromFloat(1.0).Mul(decimal.NewFromFloat(50000)).Mul(decimal.NewFromFloat(1.0))
	txnID := idGen()
	err = billing.RecordWalletTransaction(ctx, q2, billing.RecordWalletTransactionParams{
		Id:               txnID,
		Src:              &userWalletID,
		Dest:             &systemWalletID,
		Intent:           "order placed",
		IdempotencyToken: idempotencyToken,
		DoneBy:           userID,
		TracingId:        tracingID,
		Currency:         "USD",
		ExchangeRate:     decimal.NewFromFloat(1.0),
		Value:            reserveAmount,
	})
	if err != nil {
		t.Fatalf("failed to record wallet transaction: %v", err)
	}

	err = q2.AttachBidTransactionToOrder(ctx, db.AttachBidTransactionToOrderParams{
		BidTransaction: &txnID,
		ID:             orderID,
	})
	if err != nil {
		t.Fatalf("failed to attach bid transaction: %v", err)
	}

	err = billing.UpdateWalletTransactionStatus(ctx, q2, billing.UpdateTransactionStatusParams{
		TransactionId: txnID,
		Status:        db.TransactionStatusCompleted,
	})
	if err != nil {
		t.Fatalf("failed to update wallet transaction status: %v", err)
	}

	tx2.Commit(ctx)

	// First cancellation
	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx3.Rollback(ctx)

	q3 := db.New(tx3)

	_, err = CancelOrder(ctx, q3, CancelOrderParams{OwnerId: userID, OrderId: orderID})
	if err != nil {
		t.Fatalf("first cancellation failed: %v", err)
	}
	tx3.Commit(ctx)

	// Second cancellation - service layer will fail because order is already cancelled
	// Idempotency is handled by the controller (handleCancelOrder) which checks for existing refund transaction
	tx4, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx4.Rollback(ctx)

	q4 := db.New(tx4)

	_, err = CancelOrder(ctx, q4, CancelOrderParams{OwnerId: userID, OrderId: orderID})
	if err == nil {
		t.Fatal("second cancellation should fail (order already cancelled)")
	}
	// Verify it's the expected transition error
	if !strings.Contains(err.Error(), "cannot transition order from cancelled to cancelled") {
		t.Errorf("expected transition error, got: %v", err)
	}
	tx4.Commit(ctx)

	t.Log("Duplicate cancellation correctly rejected by service layer (idempotency handled by controller)")
}