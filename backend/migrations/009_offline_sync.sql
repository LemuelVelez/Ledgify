-- +goose Up
ALTER TABLE sync_operations ADD COLUMN request_hash bytea CHECK(octet_length(request_hash)=32), ADD COLUMN result_ciphertext bytea;
-- New results are encrypted, including member phone numbers. Keep the original
-- result column for a non-sensitive status and compatibility with older rows.
ALTER TABLE sync_operations ADD CONSTRAINT sync_result_pair CHECK ((request_hash IS NULL)=(result_ciphertext IS NULL));
CREATE INDEX change_log_entity_history ON change_log(institution_id,entity,entity_id,cursor);

-- Capture every core mutation, including bootstrap inserts, password changes,
-- and provider reconciliation. Never store the full row or its secrets here.
-- The lock is acquired before allocating the cursor and held through commit.
-- +goose StatementBegin
CREATE FUNCTION capture_ledger_sync_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  inst uuid;
  record_id uuid;
  payer uuid;
  v bigint;
  entity_name text;
  change_action text := 'upsert';
  previous_payer boolean := false;
  row_data jsonb;
BEGIN
  IF TG_OP='DELETE' THEN row_data := to_jsonb(OLD); ELSE row_data := to_jsonb(NEW); END IF;
  IF TG_OP='UPDATE' THEN
    IF NEW.version=OLD.version AND NEW.deleted_at IS NOT DISTINCT FROM OLD.deleted_at THEN RETURN NEW; END IF;
  END IF;
  record_id := (row_data->>'id')::uuid;
  v := (row_data->>'version')::bigint;
  IF TG_OP='DELETE' THEN v := v+1; change_action := 'delete';
  ELSIF row_data->>'deleted_at' IS NOT NULL THEN change_action := 'delete'; END IF;
  IF TG_TABLE_NAME='users' THEN
    entity_name := 'member'; inst := (row_data->>'institution_id')::uuid;
    IF TG_OP='UPDATE' THEN previous_payer := OLD.role='payer'; END IF;
    IF row_data->>'role'='payer' OR previous_payer THEN payer := record_id; END IF;
    -- A physically deleted user cannot be referenced by the change log FK.
    IF TG_OP='DELETE' THEN payer := NULL; END IF;
  ELSIF TG_TABLE_NAME='fees' THEN
    entity_name := 'fee'; inst := (row_data->>'institution_id')::uuid;
  ELSE
    entity_name := 'payment'; payer := (row_data->>'payer_id')::uuid;
    SELECT institution_id INTO STRICT inst FROM users WHERE id=payer;
  END IF;
  PERFORM id FROM institutions WHERE id=inst FOR KEY SHARE;
  IF payer IS NOT NULL THEN PERFORM id FROM users WHERE id=payer FOR KEY SHARE; END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(inst::text,0));
  INSERT INTO change_log(institution_id,entity,entity_id,payer_id,version,action,payload)
  VALUES(inst,entity_name,record_id,payer,v,change_action,'{}'::jsonb);
  IF TG_OP='DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd
-- Block concurrent core writes during the backfill and trigger installation.
LOCK TABLE users,fees,payments IN SHARE ROW EXCLUSIVE MODE;
CREATE TRIGGER users_sync_change AFTER INSERT OR UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION capture_ledger_sync_change();
CREATE TRIGGER fees_sync_change AFTER INSERT OR UPDATE OR DELETE ON fees FOR EACH ROW EXECUTE FUNCTION capture_ledger_sync_change();
CREATE TRIGGER payments_sync_change AFTER INSERT OR UPDATE ON payments FOR EACH ROW EXECUTE FUNCTION capture_ledger_sync_change();
-- Include records that predate the change log or were seeded before this migration.
-- +goose StatementBegin
DO $$
DECLARE inst uuid;
BEGIN
 FOR inst IN SELECT id FROM institutions ORDER BY id LOOP
  PERFORM pg_advisory_xact_lock(hashtextextended(inst::text,0));
  INSERT INTO change_log(institution_id,entity,entity_id,payer_id,version,action,payload)
   SELECT institution_id,'member',id,CASE WHEN role='payer' THEN id END,version,CASE WHEN deleted_at IS NULL THEN 'upsert' ELSE 'delete' END,'{}'::jsonb FROM users WHERE institution_id=inst;
  INSERT INTO change_log(institution_id,entity,entity_id,version,action,payload)
   SELECT institution_id,'fee',id,version,CASE WHEN deleted_at IS NULL THEN 'upsert' ELSE 'delete' END,'{}'::jsonb FROM fees WHERE institution_id=inst;
  INSERT INTO change_log(institution_id,entity,entity_id,payer_id,version,action,payload)
   SELECT u.institution_id,'payment',p.id,p.payer_id,p.version,CASE WHEN p.deleted_at IS NULL THEN 'upsert' ELSE 'delete' END,'{}'::jsonb FROM payments p JOIN users u ON u.id=p.payer_id WHERE u.institution_id=inst;
 END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER payments_sync_change ON payments;
DROP TRIGGER fees_sync_change ON fees;
DROP TRIGGER users_sync_change ON users;
DROP FUNCTION capture_ledger_sync_change();
DROP INDEX change_log_entity_history;
ALTER TABLE sync_operations DROP CONSTRAINT sync_result_pair,DROP COLUMN result_ciphertext,DROP COLUMN request_hash;
-- Historical change log rows remain intact; rolling back schema never deletes
-- a payment or its audit history.
