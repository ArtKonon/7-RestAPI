CREATE TABLE loans (
    id BIGSERIAL PRIMARY KEY,
    copy_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL,
    loaned_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    due_at TIMESTAMPTZ NOT NULL,
    returned_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_loans_copy
        FOREIGN KEY (copy_id)
        REFERENCES copies(id)
        ON DELETE CASCADE,
    CONSTRAINT fk_loans_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE,
    CONSTRAINT chk_loans_due_after_loan CHECK (due_at > loaned_at),
    CONSTRAINT chk_loans_returned_after_loan CHECK (returned_at IS NULL OR returned_at >= loaned_at)
);

-- A copy can be on loan only once at a time.
CREATE UNIQUE INDEX uq_loans_active_copy ON loans (copy_id) WHERE returned_at IS NULL;
CREATE INDEX idx_loans_user_id ON loans (user_id);

CREATE TRIGGER trg_loans_updated_at
BEFORE UPDATE ON loans
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();
