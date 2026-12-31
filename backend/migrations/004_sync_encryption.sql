-- +goose Up
ALTER TABLE payments ADD CONSTRAINT payments_void_reason_required CHECK(status<>'void' OR (void_reason IS NOT NULL AND length(btrim(void_reason))>0));
CREATE TABLE user_keys (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid NOT NULL UNIQUE REFERENCES users(id),
 public_key bytea NOT NULL CHECK(octet_length(public_key)=32), encrypted_backup bytea NOT NULL,
 backup_nonce bytea NOT NULL CHECK(octet_length(backup_nonce)=24), recovery_salt bytea NOT NULL,
 version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz
);
CREATE TABLE encrypted_records (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), institution_id uuid NOT NULL REFERENCES institutions(id),
 record_type text NOT NULL CHECK(record_type IN ('payer_profile','payment_note')), record_id uuid NOT NULL,
 payer_id uuid NOT NULL REFERENCES users(id), ciphertext bytea NOT NULL, nonce bytea NOT NULL CHECK(octet_length(nonce)=24),
 wrapped_keys jsonb NOT NULL CHECK(jsonb_typeof(wrapped_keys)='object'),
 version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz,
 UNIQUE(record_type,record_id)
);
CREATE TABLE sync_operations (
 id uuid PRIMARY KEY, institution_id uuid NOT NULL REFERENCES institutions(id), user_id uuid NOT NULL REFERENCES users(id),
 entity text NOT NULL, entity_id uuid NOT NULL, action text NOT NULL, result jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE change_log (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), cursor bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
 institution_id uuid NOT NULL REFERENCES institutions(id), entity text NOT NULL, entity_id uuid NOT NULL,
 payer_id uuid REFERENCES users(id), version bigint NOT NULL CHECK(version>0),
 action text NOT NULL CHECK(action IN ('upsert','delete')), payload jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX change_log_institution_cursor ON change_log(institution_id,cursor);
CREATE INDEX payments_balance ON payments(payer_id,fee_id,period_year,period_month) WHERE status='posted';
CREATE INDEX fees_institution ON fees(institution_id,status);
CREATE INDEX audit_institution_created ON audit_logs(institution_id,created_at DESC);
ALTER TABLE jobs ADD COLUMN priority integer NOT NULL DEFAULT 0, ADD COLUMN locked_at timestamptz, ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
CREATE INDEX jobs_priority_ready ON jobs(priority DESC,run_at) WHERE status='pending';
-- +goose Down
ALTER TABLE payments DROP CONSTRAINT payments_void_reason_required;
DROP INDEX jobs_priority_ready;
ALTER TABLE jobs DROP COLUMN updated_at,DROP COLUMN locked_at,DROP COLUMN priority;
DROP INDEX audit_institution_created;
DROP INDEX fees_institution;
DROP INDEX payments_balance;
DROP TABLE change_log,sync_operations,encrypted_records,user_keys;
