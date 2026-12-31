-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION protect_payment_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP = 'DELETE' THEN
  RAISE EXCEPTION 'payments cannot be deleted' USING ERRCODE='23514';
 END IF;
 IF OLD.status IN ('posted','void') THEN
  IF NEW.id IS DISTINCT FROM OLD.id OR NEW.payer_id IS DISTINCT FROM OLD.payer_id OR NEW.fee_id IS DISTINCT FROM OLD.fee_id OR
     NEW.period_year IS DISTINCT FROM OLD.period_year OR NEW.period_month IS DISTINCT FROM OLD.period_month OR
     NEW.amount_centavos IS DISTINCT FROM OLD.amount_centavos OR NEW.method IS DISTINCT FROM OLD.method OR
     NEW.collected_by IS DISTINCT FROM OLD.collected_by OR NEW.reference_no IS DISTINCT FROM OLD.reference_no OR
     NEW.client_op_id IS DISTINCT FROM OLD.client_op_id OR NEW.recorded_at IS DISTINCT FROM OLD.recorded_at OR
     NEW.deleted_at IS DISTINCT FROM OLD.deleted_at OR OLD.status='void' OR NEW.status<>'void' THEN
   RAISE EXCEPTION 'posted payments may only be voided' USING ERRCODE='23514';
  END IF;
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER payments_protect_history BEFORE UPDATE OR DELETE ON payments FOR EACH ROW EXECUTE FUNCTION protect_payment_history();
-- +goose Down
DROP TRIGGER payments_protect_history ON payments;
DROP FUNCTION protect_payment_history();
