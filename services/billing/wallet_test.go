package billing

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/shopspring/decimal"
)

// MockQueries implements the db.Queries interface for testing wallet functions
type MockQueries struct {
	wallets              map[string]*db.WalletSnapshot
	walletTransactions   map[string]*db.WalletTransaction
	idempotencyKeys      map[string]bool
	ledgerEntries        map[string][]db.TransactionLedgerEntry
	shouldFail           bool
	failureError         error
}

func NewMockQueries() *MockQueries {
	return &MockQueries{
		wallets:            make(map[string]*db.WalletSnapshot),
		walletTransactions: make(map[string]*db.WalletTransaction),
		idempotencyKeys:    make(map[string]bool),
		ledgerEntries:      make(map[string][]db.TransactionLedgerEntry),
	}
}

func (m *MockQueries) FindWalletSnapshotByOwnerId(ctx context.Context, params db.FindWalletSnapshotByOwnerIdParams) (db.WalletSnapshot, error) {
	if m.shouldFail {
		return db.WalletSnapshot{}, m.failureError
	}
	key := params.OwnerID.String() + "-" + params.WalletType.String()
	if snapshot, ok := m.wallets[key]; ok {
		return *snapshot, nil
	}
	return db.WalletSnapshot{}, sql.ErrNoRows
}

func (m *MockQueries) RecordWalletTransaction(ctx context.Context, params db.RecordWalletTransactionParams) error {
	if m.shouldFail {
		return m.failureError
	}
	if m.idempotencyKeys[params.IdempotencyToken] {
		return ErrDuplicateIdempotencyKey
	}
	m.idempotencyKeys[params.IdempotencyToken] = true
	return nil
}

func (m *MockQueries) FindWalletTransactionById(ctx context.Context, id string) (db.WalletTransaction, error) {
	if m.shouldFail {
		return db.WalletTransaction{}, m.failureError
	}
	if tx, ok := m.walletTransactions[id]; ok {
		return *tx, nil
	}
	return db.WalletTransaction{}, sql.ErrNoRows
}

func (m *MockQueries) UpdateTransactionStatusById(ctx context.Context, params db.UpdateTransactionStatusByIdParams) error {
	if m.shouldFail {
		return m.failureError
	}
	if tx, ok := m.walletTransactions[params.ID]; ok {
		tx.Status = params.Status
		return nil
	}
	return sql.ErrNoRows
}

func (m *MockQueries) CreateTransactionLedgerEntry(ctx context.Context, params db.CreateTransactionLedgerEntryParams) error {
	if m.shouldFail {
		return m.failureError
	}
	key := params.Wallet.String()
	m.ledgerEntries[key] = append(m.ledgerEntries[key], db.TransactionLedgerEntry{
		Wallet:      params.Wallet,
		Transaction: params.Transaction,
		Notes:       params.Notes,
	})
	return nil
}

func (m *MockQueries) RefreshWalletSnapshots(ctx context.Context) error {
	if m.shouldFail {
		return m.failureError
	}
	return nil
}

func (m *MockQueries) IdempotencyKeyExists(ctx context.Context, key string) (bool, error) {
	if m.shouldFail {
		return false, m.failureError
	}
	return m.idempotencyKeys[key], nil
}

func (m *MockQueries) UserHasWallet(ctx context.Context, params db.UserHasWalletParams) (bool, error) {
	if m.shouldFail {
		return false, m.failureError
	}
	key := params.Owner.String() + "-" + params.Type.String()
	_, exists := m.wallets[key]
	return exists, nil
}

func (m *MockQueries) CreateRealWallet(ctx context.Context, params db.CreateRealWalletParams) error {
	if m.shouldFail {
		return m.failureError
	}
	key := params.Owner.String() + "-real"
	m.wallets[key] = &db.WalletSnapshot{
		ID:             params.ID,
		Owner:          params.Owner,
		Type:           db.WalletTypeReal,
		CurrentBalance: params.StartingBalance.Decimal,
	}
	return nil
}

func (m *MockQueries) CreateVirtualWallet(ctx context.Context, params db.CreateVirtualWalletParams) error {
	if m.shouldFail {
		return m.failureError
	}
	key := params.Owner.String() + "-virtual"
	m.wallets[key] = &db.WalletSnapshot{
		ID:             params.ID,
		Owner:          params.Owner,
		Type:           db.WalletTypeVirtual,
		CurrentBalance: params.StartingBalance.Decimal,
	}
	return nil
}

func TestRecordWalletTransaction(t *testing.T) {
	ctx := context.Background()

	t.Run("Success", func(t *testing.T) {
		mock := NewMockQueries()

		params := RecordWalletTransactionParams{
			Id:               "txn-123",
			Src:              strPtr("wallet-1"),
			Dest:             strPtr("wallet-2"),
			Intent:           "test transfer",
			IdempotencyToken: "idem-123",
			DoneBy:           "user-123",
			TracingId:        "trace-123",
			Currency:         "USD",
			ExchangeRate:     decimal.NewFromInt(1),
			Value:            decimal.NewFromInt(100),
			ExtraData:        map[string]any{"note": "test"},
		}

		err := RecordWalletTransaction(ctx, mock, params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify idempotency key was recorded
		if !mock.idempotencyKeys["idem-123"] {
			t.Error("idempotency key should be recorded")
		}

		// Verify ledger entries were created for both src and dest
		if len(mock.ledgerEntries["wallet-1"]) != 1 {
			t.Errorf("expected 1 ledger entry for src wallet, got %d", len(mock.ledgerEntries["wallet-1"]))
		}
		if len(mock.ledgerEntries["wallet-2"]) != 1 {
			t.Errorf("expected 1 ledger entry for dest wallet, got %d", len(mock.ledgerEntries["wallet-2"]))
		}
	})

	t.Run("Duplicate idempotency key fails", func(t *testing.T) {
		mock := NewMockQueries()

		params := RecordWalletTransactionParams{
			Id:               "txn-123",
			Src:              strPtr("wallet-1"),
			Dest:             strPtr("wallet-2"),
			Intent:           "test transfer",
			IdempotencyToken: "idem-duplicate",
			DoneBy:           "user-123",
			TracingId:        "trace-123",
			Currency:         "USD",
			ExchangeRate:     decimal.NewFromInt(1),
			Value:            decimal.NewFromInt(100),
		}

		// First call succeeds
		err := RecordWalletTransaction(ctx, mock, params)
		if err != nil {
			t.Fatalf("first call should succeed: %v", err)
		}

		// Second call with same idempotency key should fail
		err = RecordWalletTransaction(ctx, mock, params)
		if err == nil {
			t.Fatal("expected ErrDuplicateIdempotencyKey")
		}
		if !errors.Is(err, ErrDuplicateIdempotencyKey) {
			t.Errorf("expected ErrDuplicateIdempotencyKey, got: %v", err)
		}
	})

	t.Run("Error propagation", func(t *testing.T) {
		mock := NewMockQueries()
		mock.shouldFail = true
		mock.failureError = errors.New("database error")

		params := RecordWalletTransactionParams{
			Id:               "txn-123",
			Src:              strPtr("wallet-1"),
			Dest:             strPtr("wallet-2"),
			Intent:           "test transfer",
			IdempotencyToken: "idem-error",
			DoneBy:           "user-123",
			TracingId:        "trace-123",
			Currency:         "USD",
			ExchangeRate:     decimal.NewFromInt(1),
			Value:            decimal.NewFromInt(100),
		}

		err := RecordWalletTransaction(ctx, mock, params)
		if err == nil {
			t.Fatal("expected error")
		}
		if err.Error() != "database error" {
			t.Errorf("expected 'database error', got: %v", err)
		}
	})
}

func TestUpdateWalletTransactionStatus(t *testing.T) {
	ctx := context.Background()

	t.Run("Valid transition Created -> Completed", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusCreated,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusCompleted,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify status was updated
		if mock.walletTransactions["txn-123"].Status != db.TransactionStatusCompleted {
			t.Errorf("expected status Completed, got %s", mock.walletTransactions["txn-123"].Status)
		}

		// Verify ledger entries were created
		if len(mock.ledgerEntries["txn-123"]) != 2 {
			t.Errorf("expected 2 ledger entries, got %d", len(mock.ledgerEntries["txn-123"]))
		}
	})

	t.Run("Valid transition Created -> Processing", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusCreated,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusProcessing,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("Valid transition Created -> Cancelled", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusCreated,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusCancelled,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("Valid transition Processing -> Completed", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusProcessing,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusCompleted,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("Valid transition Processing -> Failed", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusProcessing,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusFailed,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("Valid transition Processing -> Cancelled", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusProcessing,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusCancelled,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("Valid transition Failed -> Processing (retry)", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusFailed,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusProcessing,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("Invalid transition Created -> Failed", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusCreated,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusFailed,
		})
		if err == nil {
			t.Fatal("expected ErrInvalidTransactionTransition")
		}
		if !errors.Is(err, ErrInvalidTransactionTransition) {
			t.Errorf("expected ErrInvalidTransactionTransition, got: %v", err)
		}
	})

	t.Run("Invalid transition Completed -> Processing", func(t *testing.T) {
		mock := NewMockQueries()
		mock.walletTransactions["txn-123"] = &db.WalletTransaction{
			ID:     "txn-123",
			Status: db.TransactionStatusCompleted,
		}

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusProcessing,
		})
		if err == nil {
			t.Fatal("expected ErrInvalidTransactionTransition")
		}
		if !errors.Is(err, ErrInvalidTransactionTransition) {
			t.Errorf("expected ErrInvalidTransactionTransition, got: %v", err)
		}
	})

	t.Run("Transaction not found", func(t *testing.T) {
		mock := NewMockQueries()

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "nonexistent",
			Status:        db.TransactionStatusCompleted,
		})
		if err == nil {
			t.Fatal("expected error for non-existent transaction")
		}
		if !errors.Is(err, ErrNoWalletTransaction) {
			t.Errorf("expected ErrNoWalletTransaction, got: %v", err)
		}
	})

	t.Run("Error propagation", func(t *testing.T) {
		mock := NewMockQueries()
		mock.shouldFail = true
		mock.failureError = errors.New("database error")

		err := UpdateWalletTransactionStatus(ctx, mock, UpdateTransactionStatusParams{
			TransactionId: "txn-123",
			Status:        db.TransactionStatusCompleted,
		})
		if err == nil {
			t.Fatal("expected error")
		}
		if err.Error() != "database error" {
			t.Errorf("expected 'database error', got: %v", err)
		}
	})
}

func TestGetCurrentWalletSnapshot(t *testing.T) {
	ctx := context.Background()

	t.Run("Success", func(t *testing.T) {
		mock := NewMockQueries()
		mock.wallets["user-123-real"] = &db.WalletSnapshot{
			ID:             "wallet-1",
			Owner:          strPtr("user-123"),
			Type:           db.WalletTypeReal,
			CurrentBalance: decimal.NewFromInt(1000),
		}

		snapshot, err := GetCurrentWalletSnapshot(ctx, mock, GetWalletSnapshotParams{
			Type:    db.WalletTypeReal,
			OwnerId: "user-123",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if snapshot.ID != "wallet-1" {
			t.Errorf("expected wallet ID 'wallet-1', got %s", snapshot.ID)
		}
		if !snapshot.CurrentBalance.Equal(decimal.NewFromInt(1000)) {
			t.Errorf("expected balance 1000, got %s", snapshot.CurrentBalance.String())
		}
	})

	t.Run("Wallet not found", func(t *testing.T) {
		mock := NewMockQueries()

		_, err := GetCurrentWalletSnapshot(ctx, mock, GetWalletSnapshotParams{
			Type:    db.WalletTypeReal,
			OwnerId: "nonexistent",
		})
		if err == nil {
			t.Fatal("expected ErrWalletNotFound")
		}
		if !errors.Is(err, ErrWalletNotFound) {
			t.Errorf("expected ErrWalletNotFound, got: %v", err)
		}
	})

	t.Run("Error propagation", func(t *testing.T) {
		mock := NewMockQueries()
		mock.shouldFail = true
		mock.failureError = errors.New("database error")

		_, err := GetCurrentWalletSnapshot(ctx, mock, GetWalletSnapshotParams{
			Type:    db.WalletTypeReal,
			OwnerId: "user-123",
		})
		if err == nil {
			t.Fatal("expected error")
		}
		if err.Error() != "database error" {
			t.Errorf("expected 'database error', got: %v", err)
		}
	})
}

func TestCreateUserWallet(t *testing.T) {
	ctx := context.Background()

	t.Run("Create real wallet success", func(t *testing.T) {
		mock := NewMockQueries()

		err := CreateUserWallet(ctx, mock, CreateWalletParams{
			OwnerId: "user-123",
			Type:    db.WalletTypeReal,
			Id:      "wallet-1",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify wallet was created
		key := "user-123-real"
		if _, ok := mock.wallets[key]; !ok {
			t.Fatal("wallet should be created")
		}
		if mock.wallets[key].ID != "wallet-1" {
			t.Errorf("expected wallet ID 'wallet-1', got %s", mock.wallets[key].ID)
		}
		if mock.wallets[key].Type != db.WalletTypeReal {
			t.Errorf("expected type real, got %s", mock.wallets[key].Type)
		}
	})

	t.Run("Create virtual wallet success", func(t *testing.T) {
		mock := NewMockQueries()

		err := CreateUserWallet(ctx, mock, CreateWalletParams{
			OwnerId: "user-456",
			Type:    db.WalletTypeVirtual,
			Id:      "wallet-2",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify wallet was created
		key := "user-456-virtual"
		if _, ok := mock.wallets[key]; !ok {
			t.Fatal("wallet should be created")
		}
		if mock.wallets[key].ID != "wallet-2" {
			t.Errorf("expected wallet ID 'wallet-2', got %s", mock.wallets[key].ID)
		}
		if mock.wallets[key].Type != db.WalletTypeVirtual {
			t.Errorf("expected type virtual, got %s", mock.wallets[key].Type)
		}
	})

	t.Run("Wallet already exists", func(t *testing.T) {
		mock := NewMockQueries()
		mock.wallets["user-123-real"] = &db.WalletSnapshot{
			ID:             "wallet-existing",
			Owner:          strPtr("user-123"),
			Type:           db.WalletTypeReal,
			CurrentBalance: decimal.Zero,
		}

		err := CreateUserWallet(ctx, mock, CreateWalletParams{
			OwnerId: "user-123",
			Type:    db.WalletTypeReal,
			Id:      "wallet-new",
		})
		if err == nil {
			t.Fatal("expected ErrWalletAlreadyExists")
		}
		if !errors.Is(err, ErrWalletAlreadyExists) {
			t.Errorf("expected ErrWalletAlreadyExists, got: %v", err)
		}
	})

	t.Run("Error propagation", func(t *testing.T) {
		mock := NewMockQueries()
		mock.shouldFail = true
		mock.failureError = errors.New("database error")

		err := CreateUserWallet(ctx, mock, CreateWalletParams{
			OwnerId: "user-123",
			Type:    db.WalletTypeReal,
			Id:      "wallet-1",
		})
		if err == nil {
			t.Fatal("expected error")
		}
		if err.Error() != "database error" {
			t.Errorf("expected 'database error', got: %v", err)
		}
	})
}

func TestIsWalletTransactionTransitionValid(t *testing.T) {
	tests := []struct {
		name       string
		fromStatus db.TransactionStatus
		toStatus   db.TransactionStatus
		valid      bool
	}{
		// Valid transitions from Created
		{"Created -> Processing", db.TransactionStatusCreated, db.TransactionStatusProcessing, true},
		{"Created -> Cancelled", db.TransactionStatusCreated, db.TransactionStatusCancelled, true},
		{"Created -> Completed", db.TransactionStatusCreated, db.TransactionStatusCompleted, true},

		// Valid transitions from Processing
		{"Processing -> Failed", db.TransactionStatusProcessing, db.TransactionStatusFailed, true},
		{"Processing -> Cancelled", db.TransactionStatusProcessing, db.TransactionStatusCancelled, true},
		{"Processing -> Completed", db.TransactionStatusProcessing, db.TransactionStatusCompleted, true},

		// Valid transitions from Failed
		{"Failed -> Processing (retry)", db.TransactionStatusFailed, db.TransactionStatusProcessing, true},

		// Invalid transitions
		{"Created -> Failed", db.TransactionStatusCreated, db.TransactionStatusFailed, false},
		{"Completed -> Processing", db.TransactionStatusCompleted, db.TransactionStatusProcessing, false},
		{"Completed -> Failed", db.TransactionStatusCompleted, db.TransactionStatusFailed, false},
		{"Completed -> Cancelled", db.TransactionStatusCompleted, db.TransactionStatusCancelled, false},
		{"Cancelled -> Processing", db.TransactionStatusCancelled, db.TransactionStatusProcessing, false},
		{"Cancelled -> Completed", db.TransactionStatusCancelled, db.TransactionStatusCompleted, false},
		{"Cancelled -> Failed", db.TransactionStatusCancelled, db.TransactionStatusFailed, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := db.WalletTransaction{Status: tt.fromStatus}
			result := isWalletTransactionTransitionValid(tx, tt.toStatus)
			if result != tt.valid {
				t.Errorf("isWalletTransactionTransitionValid(%s, %s) = %v, want %v",
					tt.fromStatus, tt.toStatus, result, tt.valid)
			}
		})
	}
}

func TestRecordWalletTransactionParams(t *testing.T) {
	params := RecordWalletTransactionParams{
		Id:               "txn-123",
		Src:              strPtr("wallet-1"),
		Dest:             strPtr("wallet-2"),
		Intent:           "test transfer",
		ExtraData:        map[string]any{"key": "value"},
		IdempotencyToken: "idem-123",
		DoneBy:           "user-123",
		TracingId:        "trace-123",
		Currency:         "USD",
		ExchangeRate:     decimal.NewFromInt(1),
		Value:            decimal.NewFromInt(100),
	}

	if params.Id != "txn-123" {
		t.Errorf("Id mismatch")
	}
	if params.Src == nil || *params.Src != "wallet-1" {
		t.Errorf("Src mismatch")
	}
	if params.Dest == nil || *params.Dest != "wallet-2" {
		t.Errorf("Dest mismatch")
	}
	if params.Intent != "test transfer" {
		t.Errorf("Intent mismatch")
	}
	if params.IdempotencyToken != "idem-123" {
		t.Errorf("IdempotencyToken mismatch")
	}
}

func TestCreateWalletParams(t *testing.T) {
	params := CreateWalletParams{
		OwnerId: "user-123",
		Type:    db.WalletTypeReal,
		Id:      "wallet-123",
	}

	if params.OwnerId != "user-123" {
		t.Errorf("OwnerId mismatch")
	}
	if params.Type != db.WalletTypeReal {
		t.Errorf("Type mismatch")
	}
	if params.Id != "wallet-123" {
		t.Errorf("Id mismatch")
	}
}

func TestUpdateTransactionStatusParams(t *testing.T) {
	params := UpdateTransactionStatusParams{
		TransactionId: "txn-123",
		Status:        db.TransactionStatusCompleted,
	}

	if params.TransactionId != "txn-123" {
		t.Errorf("TransactionId mismatch")
	}
	if params.Status != db.TransactionStatusCompleted {
		t.Errorf("Status mismatch")
	}
}

func TestGetWalletSnapshotParams(t *testing.T) {
	params := GetWalletSnapshotParams{
		Type:    db.WalletTypeReal,
		OwnerId: "user-123",
	}

	if params.Type != db.WalletTypeReal {
		t.Errorf("Type mismatch")
	}
	if params.OwnerId != "user-123" {
		t.Errorf("OwnerId mismatch")
	}
}

func TestErrorDefinitions(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"ErrWalletAlreadyExists", ErrWalletAlreadyExists},
		{"ErrDuplicateIdempotencyKey", ErrDuplicateIdempotencyKey},
		{"ErrNoWalletTransaction", ErrNoWalletTransaction},
		{"ErrInvalidTransactionTransition", ErrInvalidTransactionTransition},
		{"ErrWalletNotFound", ErrWalletNotFound},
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

func strPtr(s string) *string {
	return &s
}