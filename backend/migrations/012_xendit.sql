-- +goose Up
ALTER TABLE payments DROP CONSTRAINT payments_method_check, ADD CONSTRAINT payments_method_check CHECK(method IN ('cash','paymongo','xendit'));
ALTER TABLE webhook_events DROP CONSTRAINT webhook_events_provider_check, ADD CONSTRAINT webhook_events_provider_check CHECK(provider IN ('paymongo','mysms','paymongo_transfer','xendit'));
ALTER TABLE payouts DROP CONSTRAINT payouts_provider_check, ADD CONSTRAINT payouts_provider_check CHECK(provider IN ('instapay','pesonet','xendit'));
ALTER TABLE commissions RENAME COLUMN paymongo_fee_centavos TO provider_fee_centavos;
ALTER TABLE payout_accounts RENAME COLUMN bic TO channel_code;
UPDATE payout_accounts SET status='superseded',version=version+1,updated_at=now() WHERE status IN ('active','pending');
UPDATE otp_challenges SET status='cancelled' WHERE status='pending';
UPDATE checkout_sessions c SET status='expired',updated_at=now() FROM payments p WHERE p.id=c.payment_id AND p.method='paymongo' AND c.status='pending';
-- Pending legacy payout holds are intentionally retained.
-- +goose Down
-- Narrowing these constraints fails once Xendit rows exist; account and checkout status changes cannot safely be undone.
ALTER TABLE payout_accounts RENAME COLUMN channel_code TO bic;
ALTER TABLE commissions RENAME COLUMN provider_fee_centavos TO paymongo_fee_centavos;
ALTER TABLE payouts DROP CONSTRAINT payouts_provider_check, ADD CONSTRAINT payouts_provider_check CHECK(provider IN ('instapay','pesonet'));
ALTER TABLE webhook_events DROP CONSTRAINT webhook_events_provider_check, ADD CONSTRAINT webhook_events_provider_check CHECK(provider IN ('paymongo','mysms','paymongo_transfer'));
ALTER TABLE payments DROP CONSTRAINT payments_method_check, ADD CONSTRAINT payments_method_check CHECK(method IN ('cash','paymongo'));
