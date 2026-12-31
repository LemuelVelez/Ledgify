-- +goose Up
ALTER TABLE users ADD COLUMN phone_changed_at timestamptz,
    ADD COLUMN email_changed_at timestamptz;
CREATE INDEX users_phone_lookup_idx ON users(phone_lookup) WHERE phone_lookup IS NOT NULL;
CREATE INDEX users_institution_role_status_idx ON users(institution_id,role,status) WHERE deleted_at IS NULL;
CREATE INDEX sessions_user_idx ON sessions(user_id);
CREATE TABLE auth_rate_limits (
    key_hash bytea PRIMARY KEY,
    attempts integer NOT NULL CHECK (attempts > 0),
    expires_at timestamptz NOT NULL
);
CREATE INDEX auth_rate_limits_expiry_idx ON auth_rate_limits(expires_at);

-- +goose StatementBegin
CREATE FUNCTION protect_last_active_admin() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.role = 'admin' AND OLD.status = 'active' AND OLD.deleted_at IS NULL THEN
        IF TG_OP = 'UPDATE' THEN
            IF NEW.role = 'admin' AND NEW.status = 'active' AND NEW.deleted_at IS NULL AND NEW.institution_id = OLD.institution_id THEN
                RETURN NEW;
            END IF;
        END IF;
        PERFORM id FROM institutions WHERE id = OLD.institution_id FOR UPDATE;
        IF NOT EXISTS (SELECT 1 FROM users WHERE institution_id = OLD.institution_id AND id <> OLD.id AND role = 'admin' AND status = 'active' AND deleted_at IS NULL) THEN
            RAISE EXCEPTION 'last active administrator cannot be removed' USING ERRCODE = '23514', CONSTRAINT = 'last_active_admin';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER users_protect_last_admin BEFORE UPDATE OF role,status,deleted_at,institution_id OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION protect_last_active_admin();

-- +goose Down
DROP TRIGGER users_protect_last_admin ON users;
DROP FUNCTION protect_last_active_admin();
DROP TABLE auth_rate_limits;
DROP INDEX sessions_user_idx;
DROP INDEX users_institution_role_status_idx;
DROP INDEX users_phone_lookup_idx;
ALTER TABLE users DROP COLUMN email_changed_at, DROP COLUMN phone_changed_at;
