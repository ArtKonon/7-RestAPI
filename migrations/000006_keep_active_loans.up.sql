-- An active loan is the only record of who has a copy, so it must not disappear. Loans
-- go away together with their copy or user (ON DELETE CASCADE); this trigger stops such
-- a delete while a loan is active. Finished loans are still deleted.
-- The error code makes it a foreign key violation, like ON DELETE RESTRICT.
CREATE FUNCTION forbid_active_loan_delete()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'loan % is active: copy % is not returned', OLD.id, OLD.copy_id
        USING ERRCODE = 'foreign_key_violation';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_loans_keep_active
BEFORE DELETE ON loans
FOR EACH ROW
WHEN (OLD.returned_at IS NULL)
EXECUTE FUNCTION forbid_active_loan_delete();
