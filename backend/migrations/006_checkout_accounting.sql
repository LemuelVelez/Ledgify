-- +goose Up
ALTER TABLE checkout_sessions ADD COLUMN provider_payment_id text UNIQUE,
 ADD COLUMN live_mode boolean NOT NULL DEFAULT false,
 ADD COLUMN rate_bps integer NOT NULL DEFAULT 200 CHECK(rate_bps BETWEEN 0 AND 10000);
-- +goose Down
ALTER TABLE checkout_sessions DROP COLUMN rate_bps,DROP COLUMN live_mode,DROP COLUMN provider_payment_id;
