-- +goose Up
CREATE TABLE withdrawals (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    order_number TEXT NOT NULL,
    sum_cents BIGINT NOT NULL CHECK (sum_cents > 0),
    processed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX withdrawals_user_processed_idx ON withdrawals (user_id, processed_at DESC);

-- +goose Down
DROP TABLE withdrawals;
