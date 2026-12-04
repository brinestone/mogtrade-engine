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

// RefundService handles external payment refunds for WITHDRAWALS/PAYOUTS
// NOT for order cancellations - those are internal wallet transfers
type RefundService struct {
	repo             *db.Queries
	processorFactory *payments.RefundProcessorFactory
	idGenerator      contract.IdFactory
}

func NewRefundService(repo *db.Queries, processorFactory *payments.RefundProcessorFactory, idGenerator contract.IdFactory) *RefundService {
	return &RefundService{
		repo:             repo,
		processorFactory: processorFactory,
		idGenerator:      idGenerator,
	}
}

// RefundParams contains the inputs for processing an external refund (payout/withdrawal)
type RefundParams struct {
	PaymentID        string          // Our internal payment ID (the original deposit)
	Provider         string          // Payment provider (stripe, paystack, etc.)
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

// ProcessRefund processes an external payment refund (for WITHDRAWALS/PAYOUTS)
// This is used when a user wants to withdraw funds from their wallet to their original payment method
// NOT for order cancellations - those are internal wallet transfers (system wallet → user wallet)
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

	// Verify payment can be refunded (must be a succeeded deposit)
	if payment.Status != db.PaymentStatusSucceeded {
		return RefundResult{}, ErrPaymentNotSucceeded
	}

	// Verify it's a deposit (not a payout)
	if payment.Direction != db.PaymentDirectionDeposit {
		return RefundResult{}, fmt.Errorf("can only refund deposits, not %s", payment.Direction)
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