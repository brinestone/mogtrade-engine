CREATE TABLE holdings (
    id VARCHAR(26) PRIMARY KEY,
    user_id VARCHAR(26) NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
    symbol TEXT NOT NULL,
    asset TEXT NOT NULL,
    quote_currency TEXT NOT NULL,
    quantity NUMERIC(18, 8) NOT NULL DEFAULT 0,
    average_cost_basis NUMERIC(18, 8) NOT NULL DEFAULT 0,
    total_cost_basis NUMERIC(18, 4) NOT NULL DEFAULT 0,
    realized_pnl NUMERIC(18, 4) NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, symbol)
);

CREATE INDEX idx_holdings_user ON holdings(user_id);
CREATE INDEX idx_holdings_symbol ON holdings(symbol);