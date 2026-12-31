-- +goose Up
CREATE TABLE push_tokens (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 user_id uuid NOT NULL REFERENCES users(id),
 session_family_id uuid NOT NULL,
 platform text NOT NULL CHECK(platform='android'),
 token_encrypted bytea NOT NULL,
 token_lookup bytea NOT NULL UNIQUE,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX push_tokens_user ON push_tokens(user_id);
CREATE TABLE push_reminders (
 user_id uuid NOT NULL REFERENCES users(id),
 fee_id uuid NOT NULL REFERENCES fees(id),
 period_year integer NOT NULL,
 period_month integer NOT NULL,
 reminder_date date NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,fee_id,period_year,period_month,reminder_date)
);
DROP INDEX jobs_delivery_ready;
CREATE INDEX jobs_delivery_ready ON jobs(priority DESC,run_at) WHERE kind IN ('sms_send','email_send','push_send','payment_receipt','payment_voided','contact_changed') AND status IN ('pending','running');
-- +goose Down
DELETE FROM jobs WHERE kind='push_send';
DROP INDEX jobs_delivery_ready;
CREATE INDEX jobs_delivery_ready ON jobs(priority DESC,run_at) WHERE kind IN ('sms_send','email_send','payment_receipt','payment_voided','contact_changed') AND status IN ('pending','running');
DROP TABLE push_reminders;
DROP TABLE push_tokens;
