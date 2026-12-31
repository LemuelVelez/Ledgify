-- +goose Up
ALTER TABLE payouts ADD COLUMN provider_batch_id text, ADD COLUMN submission_started_at timestamptz, ADD COLUMN actual_fee_centavos bigint CHECK(actual_fee_centavos>=0);
CREATE INDEX payout_reconciliation_ready ON payouts(updated_at,id) WHERE status='pending' AND provider_transfer_id IS NOT NULL;
-- +goose Down
DROP INDEX payout_reconciliation_ready;
ALTER TABLE payouts DROP COLUMN actual_fee_centavos,DROP COLUMN submission_started_at,DROP COLUMN provider_batch_id;
