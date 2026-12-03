-- +goose Down
DROP TABLE IF EXISTS refunds;
-- Note: Cannot remove enum value 'refunded' in PostgreSQL
-- ALTER TYPE payment_status RENAME TO payment_status_old;
-- CREATE TYPE payment_status AS ENUM ('pending', 'succeeded', 'failed', 'cancelled');
-- ALTER TABLE payments ALTER COLUMN status TYPE payment_status USING status::text::payment_status;
-- DROP TYPE payment_status_old;