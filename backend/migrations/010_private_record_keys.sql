-- +goose Up
ALTER TABLE user_keys ADD CONSTRAINT user_keys_backup_lengths CHECK (octet_length(encrypted_backup)=48 AND octet_length(recovery_salt)=32);
ALTER TABLE encrypted_records ADD CONSTRAINT encrypted_records_ciphertext_length CHECK (octet_length(ciphertext) BETWEEN 17 AND 16384);
CREATE INDEX encrypted_records_rotation ON encrypted_records(institution_id,id) WHERE deleted_at IS NULL;
-- +goose Down
DROP INDEX encrypted_records_rotation;
ALTER TABLE encrypted_records DROP CONSTRAINT encrypted_records_ciphertext_length;
ALTER TABLE user_keys DROP CONSTRAINT user_keys_backup_lengths;
