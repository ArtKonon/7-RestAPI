-- Status and price of a book live in their own columns. The previous web UI packed
-- them into description as "status|price"; such values are moved here.
ALTER TABLE books
    ADD COLUMN status VARCHAR(32) NOT NULL DEFAULT 'available',
    ADD COLUMN price NUMERIC(10, 2);

ALTER TABLE books
    ADD CONSTRAINT chk_books_status CHECK (status IN ('available', 'checked_out', 'archived')),
    ADD CONSTRAINT chk_books_price CHECK (price IS NULL OR price >= 0);

UPDATE books
SET status = split_part(description, '|', 1),
    price = NULLIF(split_part(description, '|', 2), '')::NUMERIC(10, 2),
    description = NULL
WHERE description ~ '^(available|checked_out|archived)\|([0-9]{1,8}(\.[0-9]{1,2})?)?$';

-- books was the only table without the updated_at trigger.
DROP TRIGGER IF EXISTS trg_books_updated_at ON books;
CREATE TRIGGER trg_books_updated_at
BEFORE UPDATE ON books
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- The primary key (book_id, author_id) already serves lookups by book_id.
DROP INDEX IF EXISTS idx_book_authors_book_id;

-- Category names are unique ignoring case. Existing duplicates that differ only in
-- case are merged into the oldest row first.
WITH ranked AS (
    SELECT id, MIN(id) OVER (PARTITION BY LOWER(name)) AS keep_id
    FROM categories
)
UPDATE books b
SET category_id = r.keep_id
FROM ranked r
WHERE b.category_id = r.id AND r.id <> r.keep_id;

DELETE FROM categories c
USING (
    SELECT id, MIN(id) OVER (PARTITION BY LOWER(name)) AS keep_id
    FROM categories
) r
WHERE c.id = r.id AND r.id <> r.keep_id;

CREATE UNIQUE INDEX uq_categories_name_lower ON categories (LOWER(name));

-- Every account has a password hash (empty means "cannot log in").
UPDATE users SET password_hash = '' WHERE password_hash IS NULL;
ALTER TABLE users
    ALTER COLUMN password_hash SET DEFAULT '',
    ALTER COLUMN password_hash SET NOT NULL;
