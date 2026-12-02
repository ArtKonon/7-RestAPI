ALTER TABLE users
    ALTER COLUMN password_hash DROP NOT NULL,
    ALTER COLUMN password_hash DROP DEFAULT;

DROP INDEX IF EXISTS uq_categories_name_lower;

CREATE INDEX IF NOT EXISTS idx_book_authors_book_id ON book_authors (book_id);

DROP TRIGGER IF EXISTS trg_books_updated_at ON books;

ALTER TABLE books
    DROP CONSTRAINT IF EXISTS chk_books_price,
    DROP CONSTRAINT IF EXISTS chk_books_status,
    DROP COLUMN IF EXISTS price,
    DROP COLUMN IF EXISTS status;
