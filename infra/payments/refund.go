package payments

import (
	"context"
	"errors"
	"fmt"

	"github.com/brinestone/mogtrade/core/contract"
)

var (
	ErrRefundNotSupported   = errors.New("refund not supported by provider")
	ErrRefundAmountExceeded = errors.New("refund amount exceeds original payment amount")
	ErrPaymentNotFound      = errors.New("payment not found")
	ErrRefundFailed         = errors.New("refund failed")
)

// InternalRefundProcessor handles refunds for internal payments (wallet-to-wallet)
// This is used when the original payment was an internal wallet transfer
type InternalRefundProcessor struct{}

func NewInternalRefundProcessor() *InternalRefundProcessor {
	return &InternalRefundProcessor{}
}

// CreateRefund processes a refund for an internal payment by creating a reverse wallet transaction
func (p *InternalRefundProcessor) CreateRefund(ctx context.Context, params contract.RefundParams) (contract.RefundResult, error) {
	// For internal payments, the refund is handled by the wallet system
	// This processor just acknowledges the refund request
	// The actual wallet transaction is created by the billing service
	
	return contract.RefundResult{
		ID:          params.PaymentID,
		ProviderRef: params.ProviderRef,
		Status:      contract.PaymentStatusRefunded,
		Amount:      params.Amount,
	}, nil
}

// MockRefundProcessor is a test implementation that always succeeds
type MockRefundProcessor struct {
	ShouldFail    bool
	FailureReason string
}

func NewMockRefundProcessor() *MockRefundProcessor {
	return &MockRefundProcessor{}
}

func (p *MockRefundProcessor) CreateRefund(ctx context.Context, params contract.RefundParams) (contract.RefundResult, error) {
	if p.ShouldFail {
		return contract.RefundResult{}, fmt.Errorf("%w: %s", ErrRefundFailed, p.FailureReason)
	}

	return contract.RefundResult{
		ID:          params.PaymentID,
		ProviderRef: params.ProviderRef,
		Status:      contract.PaymentStatusRefunded,
		Amount:      params.Amount,
	}, nil
}

// StripeRefundProcessor implements refunds for Stripe
type StripeRefundProcessor struct {
	secretKey string
}

func NewStripeRefundProcessor(secretKey string) *StripeRefundProcessor {
	return &StripeRefundProcessor{secretKey: secretKey}
}

func (p *StripeRefundProcessor) CreateRefund(ctx context.Context, params contract.RefundParams) (contract.RefundResult, error) {
	// TODO: Implement Stripe refund API call
	// This would use the Stripe Go SDK to create a refund
	// Example:
	// refundParams := &stripe.RefundParams{
	//     PaymentIntent: stripe.String(params.ProviderRef),
	//     Amount:        stripe.Int64(params.Amount.Mul(decimal.NewFromInt(100)).IntPart()), // Stripe uses cents
	//     Reason:        stripe.String(params.Reason),
	// }
	// refund, err := refunds.New(refundParams)
	
	return contract.RefundResult{}, fmt.Errorf("%w: Stripe refund processor not implemented", ErrRefundNotSupported)
}

// PaystackRefundProcessor implements refunds for Paystack
type PaystackRefundProcessor struct {
	secretKey string
}

func NewPaystackRefundProcessor(secretKey string) *PaystackRefundProcessor {
	return &PaystackRefundProcessor{secretKey: secretKey}
}

func (p *PaystackRefundProcessor) CreateRefund(ctx context.Context, params contract.RefundParams) (contract.RefundResult, error) {
	// TODO: Implement Paystack refund API call
	// This would make an HTTP request to Paystack's refund endpoint
	// Example endpoint: POST https://api.paystack.co/refund
	
	return contract.RefundResult{}, fmt.Errorf("%w: Paystack refund processor not implemented", ErrRefundNotSupported)
}

// RefundProcessorFactory creates refund processors based on provider name
type RefundProcessorFactory struct {
	processors map[string]contract.RefundProcessor
}

func NewRefundProcessorFactory() *RefundProcessorFactory {
	return &RefundProcessorFactory{
		processors: make(map[string]contract.RefundProcessor),
	}
}

func (f *RefundProcessorFactory) Register(provider string, processor contract.RefundProcessor) {
	f.processors[provider] = processor
}

func (f *RefundProcessorFactory) Get(provider string) (contract.RefundProcessor, error) {
	processor, ok := f.processors[provider]
	if !ok {
		return nil, fmt.Errorf("%w: no refund processor registered for provider %s", ErrRefundNotSupported, provider)
	}
	return processor, nil
}

// DefaultRefundProcessorFactory returns a factory with default processors
func DefaultRefundProcessorFactory() *RefundProcessorFactory {
	f := NewRefundProcessorFactory()
	f.Register("internal", NewInternalRefundProcessor())
	f.Register("mock", NewMockRefundProcessor())
	// Real providers would be registered with their API keys from config
	// f.Register("stripe", NewStripeRefundProcessor(os.Getenv("STRIPE_SECRET_KEY")))
	// f.Register("paystack", NewPaystackRefundProcessor(os.Getenv("PAYSTACK_SECRET_KEY")))
	return f
}