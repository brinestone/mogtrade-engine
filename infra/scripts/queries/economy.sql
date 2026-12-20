-- name: GetTotalTradeVolume :one
select
    coalesce(sum(exec_value), 0)::numeric(18,4) as total_volume
from
    executions
where
    exec_status = 'filled';

-- name: GetTotalOrdersCount :one
select
    count(*) as total_orders
from
    orders;

-- name: GetActiveMarketsCount :one
select
    count(distinct symbol) as active_markets
from
    ohlcv_1h;

-- name: GetWalletBalanceByOwnerId :one
select
    current_balance
from
    wallet_snapshots
where
    owner_id = $1
    and wallet_type = 'real'
limit
    1;

-- name: GetPortfolioValueByUserId :one
select
    coalesce(sum(h.quantity * coalesce(m.close, 0)), 0)::numeric(18,4) as portfolio_value
from
    holdings h
    left join ohlcv_1h m on m.symbol = h.symbol
where
    h.user_id = $1
    and h.quantity > 0;
