-- Dropping a table also drops its indexes and triggers.
DROP TABLE IF EXISTS copies;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS book_authors;
DROP TABLE IF EXISTS books;
DROP TABLE IF EXISTS authors;
DROP TABLE IF EXISTS categories;

DROP FUNCTION IF EXISTS set_updated_at();
