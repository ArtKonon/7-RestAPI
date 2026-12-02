package repository

import (
	"context"

	"gorm.io/gorm"

	"libratrack/internal/model"
)

// Availability counts the copies of one book.
type Availability struct {
	BookID int
	Total  int64
	// Available counts copies in the "available" status that are not on loan.
	Available int64
}

// CopyRepository stores the physical copies of books.
type CopyRepository interface {
	// Create inserts copy. An unknown book gives ErrInvalidReference and a duplicate
	// inventory number gives ErrConflict.
	Create(ctx context.Context, item *model.Copy) error
	// ListByBook returns the copies of a book ordered by id, or ErrNotFound for an
	// unknown book.
	ListByBook(ctx context.Context, bookID int) ([]model.Copy, error)
	// Availability counts the copies of a book in one query, or returns ErrNotFound.
	Availability(ctx context.Context, bookID int) (Availability, error)
}

type gormCopyRepository struct {
	db *gorm.DB
}

// NewCopyRepository returns the PostgreSQL implementation of CopyRepository.
func NewCopyRepository(db *gorm.DB) CopyRepository {
	return &gormCopyRepository{db: db}
}

func (r *gormCopyRepository) Create(ctx context.Context, item *model.Copy) error {
	return translate(r.db.WithContext(ctx).Create(item).Error)
}

func (r *gormCopyRepository) ListByBook(ctx context.Context, bookID int) ([]model.Copy, error) {
	db := r.db.WithContext(ctx)
	var exists bool
	if err := db.Raw("SELECT EXISTS (SELECT 1 FROM books WHERE id = ?)", bookID).Scan(&exists).Error; err != nil {
		return nil, translate(err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	out := make([]model.Copy, 0)
	if err := db.Where("book_id = ?", bookID).Order("id").Find(&out).Error; err != nil {
		return nil, translate(err)
	}
	return out, nil
}

func (r *gormCopyRepository) Availability(ctx context.Context, bookID int) (Availability, error) {
	var row struct {
		Total     int64
		Available int64
	}
	result := r.db.WithContext(ctx).Raw(`
		SELECT COUNT(c.id) AS total,
		       COUNT(c.id) FILTER (WHERE c.status = ? AND NOT EXISTS (
		           SELECT 1 FROM loans l WHERE l.copy_id = c.id AND l.returned_at IS NULL)) AS available
		FROM books b
		LEFT JOIN copies c ON c.book_id = b.id
		WHERE b.id = ?
		GROUP BY b.id`, model.CopyStatusAvailable, bookID).Scan(&row)
	if result.Error != nil {
		return Availability{}, translate(result.Error)
	}
	if result.RowsAffected == 0 {
		return Availability{}, ErrNotFound
	}
	return Availability{BookID: bookID, Total: row.Total, Available: row.Available}, nil
}
