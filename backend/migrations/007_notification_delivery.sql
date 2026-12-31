-- +goose Up
ALTER TABLE jobs ADD COLUMN lease_token uuid;
ALTER TABLE sms_messages ADD COLUMN warning_encrypted bytea;
ALTER TABLE sms_messages ADD COLUMN expires_at timestamptz;
ALTER TABLE sms_messages ADD COLUMN contact_snapshot boolean NOT NULL DEFAULT false;
CREATE INDEX sms_otp_challenge ON sms_messages(otp_challenge_id) WHERE otp_challenge_id IS NOT NULL;
CREATE INDEX sms_institution_history ON sms_messages(institution_id,created_at DESC) WHERE kind<>'otp';
CREATE INDEX jobs_delivery_ready ON jobs(priority DESC,run_at) WHERE kind IN ('sms_send','email_send','payment_receipt','payment_voided','contact_changed') AND status IN ('pending','running');
-- +goose Down
DROP INDEX jobs_delivery_ready;
DROP INDEX sms_institution_history;
DROP INDEX sms_otp_challenge;
ALTER TABLE sms_messages DROP COLUMN contact_snapshot,DROP COLUMN expires_at,DROP COLUMN warning_encrypted;
ALTER TABLE jobs DROP COLUMN lease_token;
