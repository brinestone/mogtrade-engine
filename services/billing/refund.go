package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/infra/payments"
	"github.com/shopspring/decimal"
)

var (
	ErrRefundAlreadyProcessed = errors.New("refund already processed for this payment")
	ErrPaymentNotSucceeded    = errors.New("cannot refund payment that has not succeeded")
	ErrInvalidRefundAmount    = errors.New("refund amount must be positive and not exceed original amount")
)

// RefundService handles refunds for external payments
type RefundService struct {
	repo            *db.Queries
	processorFactory *payments.RefundProcessorFactory
	idGenerator     contract.IdFactory
}

func NewRefundService(repo *db.Queries, processorFactory *payments.RefundProcessorFactory, idGenerator contract.IdFactory) *RefundService {
	return &RefundService{
		repo:             repo,
		processorFactory: processorFactory,
		idGenerator:      idGenerator,
	}
}

// RefundParams contains the inputs for processing a refund
type RefundParams struct {
	PaymentID        string          // Our internal payment ID
	Provider         string          // Payment provider (stripe, paystack, internal, etc.)
	Amount           decimal.Decimal // Amount to refund (can be partial)
	Reason           string          // Reason for refund
	IdempotencyToken string          // Idempotency key for retry safety
	Metadata         map[string]any  // Additional metadata
}

// RefundResult contains the result of a refund operation
type RefundResult struct {
	RefundID     string
	ProviderRef  string
	Status       contract.PaymentStatus
	Amount       decimal.Decimal
	ProviderData map[string]any
}

// ProcessRefund processes a refund for an external payment
func (s *RefundService) ProcessRefund(ctx context.Context, params RefundParams) (RefundResult, error) {
	// Validate inputs
	if params.Amount.LessThanOrEqual(decimal.Zero) {
		return RefundResult{}, ErrInvalidRefundAmount
	}

	// Get the payment from database
	payment, err := s.repo.FindPaymentById(ctx, params.PaymentID)
	if err != nil {
		return RefundResult{}, fmt.Errorf("failed to find payment: %w", err)
	}

	// Verify payment can be refunded
	if payment.Status != db.PaymentStatusSucceeded {
		return RefundResult{}, ErrPaymentNotSucceeded
	}

	if params.Amount.GreaterThan(payment.Amount) {
		return RefundResult{}, ErrInvalidRefundAmount
	}

	// Check idempotency
	existingRefund, err := s.repo.FindRefundByIdempotencyToken(ctx, params.IdempotencyToken)
	if err == nil && existingRefund.ID != "" {
		return RefundResult{
			RefundID:     existingRefund.ID,
			ProviderRef:  existingRefund.ProviderRef,
			Status:       contract.PaymentStatus(existingRefund.Status),
			Amount:       existingRefund.Amount,
		}, nil
	}

	// Get the appropriate refund processor
	processor, err := s.processorFactory.Get(params.Provider)
	if err != nil {
		return RefundResult{}, fmt.Errorf("failed to get refund processor: %w", err)
	}

	// Create refund with provider
	refundParams := contract.RefundParams{
		PaymentID:        params.PaymentID,
		ProviderRef:      payment.ProviderRef,
		Amount:           params.Amount,
		Currency:         payment.Currency,
		Reason:           params.Reason,
		IdempotencyToken: params.IdempotencyToken,
	}

	providerResult, err := processor.CreateRefund(ctx, refundParams)
	if err != nil {
		return RefundResult{}, fmt.Errorf("provider refund failed: %w", err)
	}

	// Marshal metadata to JSON
	metadataJSON, err := json.Marshal(params.Metadata)
	if err != nil {
		return RefundResult{}, fmt.Errorf("failed to marshal metadata: %w", err)
	}

	// Record refund in database
	refundID := s.idGenerator()
	_, err = s.repo.CreateRefund(ctx, db.CreateRefundParams{
		ID:               refundID,
		PaymentID:        params.PaymentID,
		Provider:         params.Provider,
		ProviderRef:      providerResult.ProviderRef,
		Amount:           params.Amount,
		Currency:         payment.Currency,
		Status:           db.PaymentStatus(providerResult.Status),
		Reason:           params.Reason,
		IdempotencyToken: params.IdempotencyToken,
		Metadata:         metadataJSON,
	})
	if err != nil {
		return RefundResult{}, fmt.Errorf("failed to record refund: %w", err)
	}

	// Update payment status if fully refunded
	if params.Amount.Equal(payment.Amount) {
		err = s.repo.UpdatePaymentStatus(ctx, db.UpdatePaymentStatusParams{
			ID:     params.PaymentID,
			Status: db.PaymentStatusRefunded,
		})
		if err != nil {
			return RefundResult{}, fmt.Errorf("failed to update payment status: %w", err)
		}
	}

	return RefundResult{
		RefundID:     refundID,
		ProviderRef:  providerResult.ProviderRef,
		Status:       providerResult.Status,
		Amount:       params.Amount,
	}, nil
}

// ProcessOrderCancellationRefund handles refund when an order is cancelled
// This is called from the order controller after cancelling an order
func (s *RefundService) ProcessOrderCancellationRefund(ctx context.Context, orderID, userID string, amount decimal.Decimal, currency, provider string) (RefundResult, error) {
	// Find the payment associated with this order
	// This requires a payment with order_id in metadata
	orderIDBytes, err := json.Marshal(orderID)
	if err != nil {
		return RefundResult{}, fmt.Errorf("failed to marshal order ID: %w", err)
	}

	payment, err := s.repo.FindPaymentByOrderReference(ctx, orderIDBytes)
	if err != nil {
		// No external payment found, refund handled by wallet system
		return RefundResult{}, nil
	}

	if amount.GreaterThan(payment.Amount) {
		return RefundResult{}, ErrInvalidRefundAmount
	}

	idempotencyToken := fmt.Sprintf("cancel-refund-%s", orderID)

	return s.ProcessRefund(ctx, RefundParams{
		PaymentID:        payment.ID,
		Provider:         provider,
		Amount:           amount,
		Reason:           "Order cancelled",
		IdempotencyToken: idempotencyToken,
		Metadata: map[string]any{
			"order_id": orderID,
			"user_id":  userID,
		},
	})
}