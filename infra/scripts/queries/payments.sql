-- name: FindPaymentById :one
select
    *
from
    payments
where
    id = $1
limit
    1;

-- name: FindPaymentByOrderReference :one
select
    *
from
    payments
where
    metadata->>'order_id' = $1
limit
    1;

-- name: CreateRefund :one
insert into
    refunds (
        id,
        payment_id,
        provider,
        provider_ref,
        amount,
        currency,
        status,
        reason,
        idempotency_token,
        metadata
    )
values
    ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
returning
    *;

-- name: FindRefundByIdempotencyToken :one
select
    *
from
    refunds
where
    idempotency_token = $1
limit
    1;

-- name: FindRefundById :one
select
    *
from
    refunds
where
    id = $1
limit
    1;

-- name: UpdatePaymentStatus :exec
update payments
set
    status = $2,
    updated_at = now()
where
    id = $1;

-- name: FindRefundsByPayment :many
select
    *
from
    refunds
where
    payment_id = $1
order by
    created_at desc;