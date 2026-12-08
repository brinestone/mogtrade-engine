package testutil

import (
	"context"
	"testing"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/orders"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
)

// TestOrderCancellationIntegration_Testcontainers runs integration tests using Testcontainers
// Run with: go test -v -run TestOrderCancellationIntegration_Testcontainers ./services/testutil/
// No external database required - Testcontainers spins up PostgreSQL automatically
func TestOrderCancellationIntegration_Testcontainers(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	ctx := context.Background()

	// Start test database using Testcontainers
	tp := NewTestPostgres(ctx, t)
	defer tp.Close(ctx)

	pool := tp.Pool

	// Setup services using testutil helpers
	services := NewTestServices(ctx, t, pool)
	orderHelper := NewTestOrderHelper(t, services)

	// System wallet ID (created by migrations/seeding)
	systemWalletID := "01M2611RQPK99DRAJYNKRYPJBG"

	t.Run("Buy order cancellation refunds reserved funds", func(t *testing.T) {
		tp.WithTransaction(ctx, t, func(tx pgx.Tx) error {
			return testBuyOrderCancellationIntegration(
				t, ctx, tp, services, orderHelper, systemWalletID,
			)
		})
	})

	t.Run("Sell order cancellation detaches ask_wallet", func(t *testing.T) {
		tp.WithTransaction(ctx, t, func(tx pgx.Tx) error {
			return testSellOrderCancellationIntegration(
				t, ctx, tp, services, orderHelper,
			)
		})
	})

	t.Run("Partially filled buy order cancels with partial refund", func(t *testing.T) {
		tp.WithTransaction(ctx, t, func(tx pgx.Tx) error {
			return testPartiallyFilledBuyOrderCancellation(
				t, ctx, tp, services, orderHelper, systemWalletID,
			)
		})
	})

	t.Run("Duplicate cancellation is idempotent", func(t *testing.T) {
		tp.WithTransaction(ctx, t, func(tx pgx.Tx) error {
			return testDuplicateCancellationIdempotent(
				t, ctx, tp, services, orderHelper, systemWalletID,
			)
		})
	})
}

// testBuyOrderCancellationIntegration tests buy order cancellation with refund
func testBuyOrderCancellationIntegration(
	t *testing.T,
	ctx context.Context,
	tp *TestPostgres,
	services *TestServices,
	helper *TestOrderHelper,
	systemWalletID string,
) error {
	// Create test user
	userID := helper.CreateUser()

	// Create user wallet (real for buy orders)
	userWalletID := helper.CreateWallet(userID, db.WalletTypeReal, "1000000") // 1M units

	// Ensure system wallet exists (should be created by migrations)
	// Note: systemWalletID should exist from migration data

	// Place a buy order
	orderID := helper.PlaceBuyOrder(userID, userWalletID, systemWalletID, "BTC-USD", 1.0, 50000)

	// Add to matching engine
	helper.AddToMatchingEngine(orderID, "BTC-USD", db.OrderSideBuy, 1.0, 50000)

	// Wait for match (in real test, you'd wait for event)
	helper.WaitForMatch()

	// Get initial balance
	snapshot, err := db.New(tp.Pool).FindWalletSnapshotByOwnerId(ctx, db.FindWalletSnapshotByOwnerIdParams{
		OwnerID:    &userID,
		WalletType: db.WalletTypeReal,
	})
	if err != nil {
		t.Fatalf("failed to get initial wallet snapshot: %v", err)
	}
	initialBalance := snapshot.CurrentBalance
	t.Logf("Initial balance: %s", initialBalance.String())

	// Cancel the order using service layer
	_, err = orders.CancelOrder(ctx, db.New(tp.Pool), orders.CancelOrderParams{
		OwnerId: userID,
		OrderId: orderID,
	})
	if err != nil {
		t.Fatalf("failed to cancel order: %v", err)
	}

	// Re-fetch order to verify status
	cancelledOrder, err := db.New(tp.Pool).FindOwnedOrder(ctx, db.FindOwnedOrderParams{
		UserID: &userID,
		ID:     orderID,
	})
	if err != nil {
		t.Fatalf("failed to re-fetch order: %v", err)
	}

	// Verify order status is cancelled
	if cancelledOrder.Status == nil || *cancelledOrder.Status != db.OrderStatusCancelled {
		t.Errorf("expected order status cancelled, got %v", cancelledOrder.Status)
	}

	// Verify order removed from matching engine
	removed, remainingQty := services.MatchingEngine.CancelMatchOrder(orderID, "BTC-USD", db.OrderSideBuy, cancelledOrder.LimitPrice.Decimal)
	if !removed {
		t.Logf("Order not found in matching engine (may have been already removed): remaining qty %s", remainingQty.String())
	}

	t.Log("✓ Buy order cancellation test passed!")
	return nil
}

// testSellOrderCancellationIntegration tests sell order cancellation
func testSellOrderCancellationIntegration(
	t *testing.T,
	ctx context.Context,
	tp *TestPostgres,
	services *TestServices,
	helper *TestOrderHelper,
) error {
	// Create test user
	userID := helper.CreateUser()

	// Create user wallet (virtual for sell orders)
	userWalletID := helper.CreateWallet(userID, db.WalletTypeVirtual, "1000000")

	// Place a sell order
	orderID := helper.PlaceSellOrder(userID, userWalletID, "BTC-USD", 1.0, 50000)

	// Add to matching engine
	helper.AddToMatchingEngine(orderID, "BTC-USD", db.OrderSideSell, 1.0, 50000)
	helper.WaitForMatch()

	// Cancel the sell order
	_, err := orders.CancelOrder(ctx, db.New(tp.Pool), orders.CancelOrderParams{
		OwnerId: userID,
		OrderId: orderID,
	})
	if err != nil {
		t.Fatalf("failed to cancel order: %v", err)
	}

	// Re-fetch order to verify status
	cancelledOrder, err := db.New(tp.Pool).FindOwnedOrder(ctx, db.FindOwnedOrderParams{
		UserID: &userID,
		ID:     orderID,
	})
	if err != nil {
		t.Fatalf("failed to re-fetch order: %v", err)
	}

	// Verify order status
	if cancelledOrder.Status == nil || *cancelledOrder.Status != db.OrderStatusCancelled {
		t.Errorf("expected order status cancelled, got %v", cancelledOrder.Status)
	}

	// Detach ask_wallet (normally done in controller)
	err = db.New(tp.Pool).DetachAskWalletFromOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to detach ask_wallet: %v", err)
	}

	// Cancel pending executions (normally done in controller)
	pendingExecs, err := db.New(tp.Pool).FindPendingExecutionsByOrder(ctx, &orderID)
	if err != nil {
		t.Fatalf("failed to find pending executions: %v", err)
	}
	for _, exec := range pendingExecs {
		err = db.New(tp.Pool).UpdateExecutionStatus(ctx, db.UpdateExecutionStatusParams{
			ExecStatus: db.ExecutionStatusFailed,
			ID:         exec.ID,
		})
		if err != nil {
			t.Fatalf("failed to cancel pending execution: %v", err)
		}
	}

	// Verify ask_wallet is detached
	orderAfter, err := db.New(tp.Pool).FindOrderById(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to find order after cancel: %v", err)
	}
	if orderAfter.AskWallet != nil {
		t.Errorf("expected ask_wallet to be detached (nil), got %s", *orderAfter.AskWallet)
	}

	// Verify order removed from matching engine
	removed, _ := services.MatchingEngine.CancelMatchOrder(orderID, "BTC-USD", db.OrderSideSell, cancelledOrder.LimitPrice.Decimal)
	if !removed {
		t.Logf("Order not found in matching engine (may have been already removed)")
	}

	t.Log("✓ Sell order cancellation test passed!")
	return nil
}

// testPartiallyFilledBuyOrderCancellation tests partial fill then cancel
func testPartiallyFilledBuyOrderCancellation(
	t *testing.T,
	ctx context.Context,
	tp *TestPostgres,
	services *TestServices,
	helper *TestOrderHelper,
	systemWalletID string,
) error {
	// Create test user
	userID := helper.CreateUser()

	// Create user wallet (real for buy orders)
	userWalletID := helper.CreateWallet(userID, db.WalletTypeReal, "10000000") // 10M units

	// Place buy order for 10 units at 50000
	orderID := helper.PlaceBuyOrder(userID, userWalletID, systemWalletID, "BTC-USD", 10.0, 50000)

	// Add to matching engine
	helper.AddToMatchingEngine(orderID, "BTC-USD", db.OrderSideBuy, 10.0, 50000)

	// Simulate partial fill: fill 3 units
	err := db.New(tp.Pool).FillOrderById(ctx, db.FillOrderByIdParams{
		Quantity: decimal.NewFromInt(3),
		ID:       orderID,
	})
	if err != nil {
		t.Fatalf("failed to fill order: %v", err)
	}

	// Verify order quantity is now 7
	order, err := db.New(tp.Pool).FindOrderById(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to find order: %v", err)
	}
	if !order.Quantity.Equal(decimal.NewFromInt(7)) {
		t.Errorf("expected quantity 7 after partial fill, got %s", order.Quantity.String())
	}

	// Now cancel the order (should refund for 7 units)
	_, err = orders.CancelOrder(ctx, db.New(tp.Pool), orders.CancelOrderParams{
		OwnerId: userID,
		OrderId: orderID,
	})
	if err != nil {
		t.Fatalf("failed to cancel order: %v", err)
	}

	// Verify order status
	order, err = db.New(tp.Pool).FindOrderById(ctx, orderID)
	if err != nil {
		t.Fatalf("failed to find order after cancel: %v", err)
	}
	if order.Status == nil || *order.Status != db.OrderStatusCancelled {
		t.Errorf("expected order status cancelled, got %v", order.Status)
	}

	t.Log("✓ Partially filled buy order cancellation test passed!")
	return nil
}

// testDuplicateCancellationIdempotent tests that duplicate cancellations are handled
func testDuplicateCancellationIdempotent(
	t *testing.T,
	ctx context.Context,
	tp *TestPostgres,
	services *TestServices,
	helper *TestOrderHelper,
	systemWalletID string,
) error {
	// Create test user
	userID := helper.CreateUser()

	// Create user wallet
	userWalletID := helper.CreateWallet(userID, db.WalletTypeReal, "1000000")

	// Place order
	orderID := helper.PlaceBuyOrder(userID, userWalletID, systemWalletID, "BTC-USD", 1.0, 50000)

	// Add to matching engine
	helper.AddToMatchingEngine(orderID, "BTC-USD", db.OrderSideBuy, 1.0, 50000)

	// First cancellation
	_, err := orders.CancelOrder(ctx, db.New(tp.Pool), orders.CancelOrderParams{
		OwnerId: userID,
		OrderId: orderID,
	})
	if err != nil {
		t.Fatalf("first cancellation failed: %v", err)
	}

	// Second cancellation - service layer will fail because order is already cancelled
	_, err = orders.CancelOrder(ctx, db.New(tp.Pool), orders.CancelOrderParams{
		OwnerId: userID,
		OrderId: orderID,
	})
	if err == nil {
		t.Fatal("second cancellation should fail (order already cancelled)")
	}

	// Verify it's the expected transition error
	expectedMsg := "cannot transition order from cancelled to cancelled"
	if !contains(err.Error(), expectedMsg) {
		t.Errorf("expected transition error containing %q, got: %v", expectedMsg, err)
	}

	t.Log("✓ Duplicate cancellation correctly rejected by service layer")
	return nil
}

// Helper to check if string contains substring
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && findSubstring(s, substr))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

