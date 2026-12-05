-- name: CreateHolding :one
INSERT INTO holdings (
    id,
    user_id,
    symbol,
    asset,
    quote_currency,
    quantity,
    average_cost_basis,
    total_cost_basis,
    realized_pnl
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetHolding :one
SELECT * FROM holdings
WHERE user_id = $1 AND symbol = $2
LIMIT 1;

-- name: GetHoldingById :one
SELECT * FROM holdings
WHERE id = $1
LIMIT 1;

-- name: ListHoldings :many
SELECT * FROM holdings
WHERE user_id = $1 AND quantity > 0
ORDER BY symbol;

-- name: UpdateHolding :one
UPDATE holdings
SET
    quantity = $2,
    average_cost_basis = $3,
    total_cost_basis = $4,
    realized_pnl = $5,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateHoldingQuantity :exec
UPDATE holdings
SET
    quantity = quantity + $1,
    total_cost_basis = total_cost_basis + $2,
    updated_at = now()
WHERE user_id = $3 AND symbol = $4;

-- name: UpdateHoldingOnBuy :one
UPDATE holdings
SET
    quantity = quantity + $1::numeric,
    total_cost_basis = total_cost_basis + $2::numeric,
    average_cost_basis = (total_cost_basis + $2::numeric) / (quantity + $1::numeric),
    updated_at = now()
WHERE user_id = $3::varchar AND symbol = $4::text
RETURNING *;

-- name: UpdateHoldingOnSell :one
UPDATE holdings
SET
    quantity = quantity - $1::numeric,
    total_cost_basis = total_cost_basis - ($1::numeric * average_cost_basis),
    realized_pnl = realized_pnl + ($2::numeric - ($1::numeric * average_cost_basis)),
    updated_at = now()
WHERE user_id = $3::varchar AND symbol = $4::text
RETURNING *;

-- name: DeleteHolding :exec
DELETE FROM holdings
WHERE id = $1;

-- name: GetHoldingsWithPrices :many
SELECT
    h.id,
    h.user_id,
    h.symbol,
    h.asset,
    h.quote_currency,
    h.quantity,
    h.average_cost_basis,
    h.total_cost_basis,
    h.realized_pnl,
    h.created_at,
    h.updated_at,
    COALESCE(m.close, 0)::numeric as current_price,
    (h.quantity * COALESCE(m.close, 0))::numeric as current_value,
    ((h.quantity * COALESCE(m.close, 0)) - h.total_cost_basis)::numeric as unrealized_pnl,
    (h.realized_pnl + ((h.quantity * COALESCE(m.close, 0)) - h.total_cost_basis))::numeric as total_pnl,
    CASE WHEN h.total_cost_basis > 0
         THEN (((h.quantity * COALESCE(m.close, 0)) - h.total_cost_basis + h.realized_pnl) / h.total_cost_basis * 100)::numeric
         ELSE 0::numeric END as return_pct
FROM holdings h
LEFT JOIN ohlcv_1h m ON m.symbol = h.symbol
WHERE h.user_id = $1 AND h.quantity > 0
ORDER BY h.symbol;