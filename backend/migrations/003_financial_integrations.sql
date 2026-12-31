-- +goose Up
CREATE TABLE checkout_sessions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), payment_id uuid NOT NULL UNIQUE REFERENCES payments(id),
 provider_session_id text UNIQUE, checkout_url text, reference_number text NOT NULL UNIQUE,
 status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','paid','failed','expired')),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX checkout_pending ON checkout_sessions(created_at) WHERE status='pending';
CREATE TABLE commissions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), payment_id uuid NOT NULL UNIQUE REFERENCES payments(id),
 rate_bps integer NOT NULL CHECK(rate_bps BETWEEN 0 AND 10000), gross_centavos bigint NOT NULL CHECK(gross_centavos>0),
 paymongo_fee_centavos bigint NOT NULL CHECK(paymongo_fee_centavos>=0), net_centavos bigint NOT NULL CHECK(net_centavos>=0),
 commission_centavos bigint NOT NULL CHECK(commission_centavos>=0), school_share_centavos bigint NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(net_centavos=gross_centavos-paymongo_fee_centavos), CHECK(school_share_centavos=net_centavos-commission_centavos)
);
CREATE TABLE payout_accounts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), institution_id uuid NOT NULL REFERENCES institutions(id),
 beneficiary text NOT NULL CHECK(beneficiary IN ('platform','school')), type text NOT NULL CHECK(type IN ('ewallet','bank')),
 institution_name text NOT NULL, bic text NOT NULL, account_name text NOT NULL, account_number bytea NOT NULL,
 account_last_four text NOT NULL CHECK(length(account_last_four)=4),
 status text NOT NULL CHECK(status IN ('pending','active','superseded','rejected')),
 submitted_by uuid NOT NULL REFERENCES users(id), approved_by uuid REFERENCES users(id),
 version bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz
);
CREATE UNIQUE INDEX payout_active_account ON payout_accounts(institution_id,beneficiary) WHERE status='active' AND deleted_at IS NULL;
CREATE UNIQUE INDEX payout_pending_account ON payout_accounts(institution_id,beneficiary) WHERE status='pending' AND deleted_at IS NULL;
CREATE TABLE payouts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), institution_id uuid NOT NULL REFERENCES institutions(id),
 beneficiary text NOT NULL CHECK(beneficiary IN ('platform','school')), account_id uuid NOT NULL REFERENCES payout_accounts(id),
 requested_by uuid NOT NULL REFERENCES users(id), client_op_id uuid NOT NULL UNIQUE, reference_number text NOT NULL UNIQUE,
 provider_transfer_id text UNIQUE, provider text NOT NULL CHECK(provider IN ('instapay','pesonet')),
 amount_centavos bigint NOT NULL CHECK(amount_centavos>0), transfer_fee_centavos bigint NOT NULL CHECK(transfer_fee_centavos>=0),
 status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','succeeded','failed')),
 failure_code text, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK(amount_centavos>transfer_fee_centavos)
);
CREATE INDEX payouts_pending ON payouts(updated_at) WHERE status='pending';
CREATE TABLE payout_ledger (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), institution_id uuid NOT NULL REFERENCES institutions(id),
 beneficiary text NOT NULL CHECK(beneficiary IN ('platform','school')),
 entry_type text NOT NULL CHECK(entry_type IN ('credit','hold','release','adjustment')),
 amount_centavos bigint NOT NULL CHECK(amount_centavos<>0), payment_id uuid REFERENCES payments(id), payout_id uuid REFERENCES payouts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK((entry_type='credit' AND payment_id IS NOT NULL AND payout_id IS NULL AND amount_centavos>0) OR
 (entry_type='hold' AND payout_id IS NOT NULL AND payment_id IS NULL AND amount_centavos<0) OR
 (entry_type='release' AND payout_id IS NOT NULL AND payment_id IS NULL AND amount_centavos>0) OR
 (entry_type='adjustment' AND (payment_id IS NOT NULL OR payout_id IS NOT NULL)))
);
CREATE UNIQUE INDEX payout_payment_credit ON payout_ledger(payment_id,beneficiary) WHERE entry_type='credit';
CREATE UNIQUE INDEX payout_hold_release ON payout_ledger(payout_id,entry_type) WHERE entry_type IN ('hold','release');
CREATE INDEX payout_balance ON payout_ledger(institution_id,beneficiary);
CREATE TABLE otp_challenges (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid NOT NULL REFERENCES users(id), session_id uuid NOT NULL REFERENCES sessions(id),
 action text NOT NULL CHECK(action IN ('payout','account_set','account_submit','account_approve')),
 beneficiary text NOT NULL CHECK(beneficiary IN ('platform','school')), amount_centavos bigint CHECK(amount_centavos>=0),
 transfer_fee_centavos bigint CHECK(transfer_fee_centavos>=0), account_id uuid REFERENCES payout_accounts(id),
 action_payload bytea, binding_hash bytea NOT NULL, code_hmac bytea NOT NULL,
 channel text NOT NULL CHECK(channel IN ('sms','email')), status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','used','expired','cancelled','failed')),
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 5), created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL, last_sent_at timestamptz NOT NULL DEFAULT now(), used_at timestamptz
);
CREATE INDEX otp_user_created ON otp_challenges(user_id,created_at);
ALTER TABLE users ADD COLUMN payout_blocked_until timestamptz, ADD COLUMN payout_password_failures integer NOT NULL DEFAULT 0 CHECK(payout_password_failures>=0), ADD COLUMN payout_code_failures integer NOT NULL DEFAULT 0 CHECK(payout_code_failures>=0);
CREATE TABLE sms_messages (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), institution_id uuid NOT NULL REFERENCES institutions(id), user_id uuid REFERENCES users(id),
 kind text NOT NULL CHECK(kind IN ('otp','receipt','void','reminder','payout','account_change','security')),
 recipient_encrypted bytea NOT NULL, body_encrypted bytea, status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','accepted','sent','delivered','failed','unknown')),
 batch_id text UNIQUE, provider_sms_id text, warning text, error_code text, fee_id uuid REFERENCES fees(id),
 period_year integer CHECK(period_year BETWEEN 1900 AND 9999), period_month integer CHECK(period_month BETWEEN 1 AND 12), reminder_date date,
 otp_challenge_id uuid REFERENCES otp_challenges(id), automatic boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX sms_daily_reminder ON sms_messages(user_id,fee_id,period_year,period_month,reminder_date) WHERE kind='reminder' AND automatic;
CREATE TABLE webhook_events (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), provider text NOT NULL CHECK(provider IN ('paymongo','mysms','paymongo_transfer')),
 event_key text NOT NULL, event_type text NOT NULL, received_at timestamptz NOT NULL DEFAULT now(), UNIQUE(provider,event_key)
);
-- +goose Down
DROP TABLE webhook_events,sms_messages,otp_challenges,payout_ledger,payouts,payout_accounts,commissions,checkout_sessions;
ALTER TABLE users DROP COLUMN payout_code_failures,DROP COLUMN payout_password_failures,DROP COLUMN payout_blocked_until;
