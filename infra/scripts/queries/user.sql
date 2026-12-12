-- name: CountTotalVerifiedUsers :one
select
    count(u.*)::bigint as total_verified_user_count
from
    "user" u
    inner join kyc_records kp on kp.user_id = u.id
    and kp.status = 'verified';

-- name: CountTotalUsers :one
select
    count(u.*)::bigint as total_user_count
from
    "user" u;