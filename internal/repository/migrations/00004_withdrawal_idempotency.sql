-- +goose Up
ALTER TABLE withdrawals ADD COLUMN idempotency_key TEXT;
CREATE UNIQUE INDEX withdrawals_user_key_idx ON withdrawals (user_id, idempotency_key);

-- +goose Down
DROP INDEX withdrawals_user_key_idx;
ALTER TABLE withdrawals DROP COLUMN idempotency_key;
