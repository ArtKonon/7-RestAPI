package repository

import (
	"context"

	"libratrack/internal/model"
)

// CreateCopy stores a copy of a book. An unknown book gives ErrNotFound, a used
// inventory number ErrConflict.
func (s *Store) CreateCopy(ctx context.Context, item model.Copy) (model.Copy, error) {
	if err := item.Normalize(); err != nil {
		return model.Copy{}, invalid(err)
	}
	err := s.db.WithContext(ctx).Create(&item).Error
	return item, translate(err)
}

// Copies returns the copies of a book, ordered by id. An unknown book gives ErrNotFound.
func (s *Store) Copies(ctx context.Context, bookID int) ([]model.Copy, error) {
	db := s.db.WithContext(ctx)
	if _, err := one[model.Book](db.Where("id = ?", bookID), notFound("book")); err != nil {
		return nil, err
	}
	return all[model.Copy](db.Where("book_id = ?", bookID).Order("id"))
}

// Availability counts the copies of a book. An unknown book gives ErrNotFound.
func (s *Store) Availability(ctx context.Context, bookID int) (model.Availability, error) {
	return one[model.Availability](s.db.WithContext(ctx).Raw(`
		SELECT b.id AS book_id,
		       COUNT(c.id) AS total_copies,
		       COUNT(c.id) FILTER (WHERE c.status = ? AND NOT EXISTS (
		           SELECT 1 FROM loans l WHERE l.copy_id = c.id AND l.returned_at IS NULL)) AS available_copies
		FROM books b
		LEFT JOIN copies c ON c.book_id = b.id
		WHERE b.id = ?
		GROUP BY b.id`, model.CopyStatusAvailable, bookID), notFound("book"))
}
