-- Remove only the demo rows added by the up migration; data created by users stays.
-- Deleting a book cascades to its copies and author links.
DELETE FROM copies
WHERE inventory_no IN (SELECT 'INV-' || n FROM generate_series(1, 20) AS n);

DELETE FROM books
WHERE isbn IN (
    '9780451524935', '9780451526342', '9780553293357', '9780486282114', '9780547928227',
    '9780062316097', '9780141439518', '9780441172719', '9780441478125'
);

DELETE FROM authors a
WHERE a.full_name IN (
    'George Orwell', 'Isaac Asimov', 'Mary Shelley', 'Percy Bysshe Shelley', 'J.R.R. Tolkien',
    'Yuval Noah Harari', 'Jane Austen', 'Frank Herbert', 'Ursula K. Le Guin'
)
AND NOT EXISTS (SELECT 1 FROM book_authors ba WHERE ba.author_id = a.id);

DELETE FROM categories c
WHERE c.name IN ('Fantasy', 'Science Fiction', 'History', 'Drama')
AND NOT EXISTS (SELECT 1 FROM books b WHERE b.category_id = c.id);
