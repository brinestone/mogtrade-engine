drop index if exists idx_payments_status;

drop index if exists idx_payments_user;

drop index if exists uidx_provider_provider_ref;

DROP TABLE IF EXISTS payments;

DROP TYPE IF EXISTS payment_status;

DROP TYPE IF EXISTS payment_direction;