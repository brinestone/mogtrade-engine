-- +goose Up
ALTER TYPE payment_status ADD VALUE IF NOT EXISTS 'refunded';

CREATE TABLE refunds (
    id VARCHAR(26) PRIMARY KEY,
    payment_id VARCHAR(26) NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    provider_ref TEXT NOT NULL,
    amount NUMERIC(18,4) NOT NULL,
    currency TEXT NOT NULL,
    status payment_status NOT NULL DEFAULT 'pending',
    reason TEXT NOT NULL,
    idempotency_token TEXT NOT NULL UNIQUE,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_ref)
);
CREATE INDEX idx_refunds_payment ON refunds(payment_id);
CREATE INDEX idx_refunds_status ON refunds(status);

-- +goose Down
DROP TABLE IF EXISTS refunds;