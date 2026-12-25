package repository

import (
	"context"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"libratrack/internal/model"
)

// BookFilter selects a page of books. CategoryID 0 and an empty Search do not filter.
type BookFilter struct {
	CategoryID int
	// Search is a part of the title, of an author name or of the category, in any case.
	Search string
	Offset int
	Limit  int
}

// CreateBook stores a book. Its category and authors are given by id or by name: an id
// must exist, and a new name creates a record.
func (s *Store) CreateBook(ctx context.Context, book model.Book) (model.Book, error) {
	if err := book.Normalize(); err != nil {
		return model.Book{}, invalid(err)
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := resolveNames(tx, &book); err != nil {
			return err
		}
		// "Authors.*" links the book to its authors, but does not write the authors.
		return tx.Omit("Category", "Authors.*").Create(&book).Error
	})
	if err != nil {
		return model.Book{}, translate(err)
	}
	return s.Book(ctx, book.ID)
}

// UpdateBook replaces every field of a book. It finds the category and the authors as
// CreateBook does.
func (s *Store) UpdateBook(ctx context.Context, id int, book model.Book) (model.Book, error) {
	if err := book.Normalize(); err != nil {
		return model.Book{}, invalid(err)
	}
	book.ID = id
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Of two changes at the same moment the second one waits here. Otherwise the book
		// could get the authors of both.
		if _, err := one[model.Book](tx.Clauses(forUpdate).Where("id = ?", id), notFound("book")); err != nil {
			return err
		}
		if err := resolveNames(tx, &book); err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM book_authors WHERE book_id = ?", id).Error; err != nil {
			return err
		}
		// Select("*") writes the empty fields too.
		return tx.Select("*").Omit("CreatedAt", "Category", "Authors.*").Updates(&book).Error
	})
	if err != nil {
		return model.Book{}, translate(err)
	}
	return s.Book(ctx, id)
}

// resolveNames gives an id to the category and the authors that have only a name. A
// known author keeps the stored bio.
func resolveNames(tx *gorm.DB, book *model.Book) error {
	if book.CategoryID == 0 {
		// Another request may create the same category at this moment. Then the insert waits
		// for it and does nothing.
		category := model.Category{Name: book.Category.Name}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&category).Error; err != nil {
			return err
		}
		if err := tx.Where("LOWER(name) = LOWER(?)", category.Name).Take(&category).Error; err != nil {
			return err
		}
		book.CategoryID = category.ID
	}
	for i := range book.Authors {
		author := &book.Authors[i]
		if author.ID == 0 {
			if err := tx.Where("full_name = ?", author.FullName).FirstOrCreate(author).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteBook deletes a book with its copies and their finished loans. While a copy is on
// loan the book stays: ErrConflict.
func (s *Store) DeleteBook(ctx context.Context, id int) error {
	result := s.db.WithContext(ctx).Delete(&model.Book{}, id)
	if result.Error == nil && result.RowsAffected == 0 {
		return notFound("book")
	}
	return translate(result.Error)
}

// Book returns a book with its category and authors.
func (s *Store) Book(ctx context.Context, id int) (model.Book, error) {
	book, err := one[model.Book](withRelations(s.db.WithContext(ctx)).Where("id = ?", id), notFound("book"))
	sortAuthors(book)
	return book, err
}

// Books returns a page of books with their categories and authors, ordered by id.
func (s *Store) Books(ctx context.Context, filter BookFilter) ([]model.Book, error) {
	query := withRelations(s.db.WithContext(ctx)).Order("id").Offset(filter.Offset).Limit(filter.Limit)
	if filter.CategoryID != 0 {
		query = query.Where("category_id = ?", filter.CategoryID)
	}
	if filter.Search != "" {
		pattern := likePattern(filter.Search)
		query = query.Where(`(LOWER(title) LIKE ?
			OR EXISTS (SELECT 1 FROM categories c WHERE c.id = books.category_id AND LOWER(c.name) LIKE ?)
			OR EXISTS (SELECT 1 FROM book_authors ba JOIN authors a ON a.id = ba.author_id
				WHERE ba.book_id = books.id AND LOWER(a.full_name) LIKE ?))`, pattern, pattern, pattern)
	}
	books, err := all[model.Book](query)
	for _, book := range books {
		sortAuthors(book)
	}
	return books, err
}

// BookPosition returns the place of a book in the list of all books, starting at 1.
func (s *Store) BookPosition(ctx context.Context, id int) (int, error) {
	var position int64
	err := s.db.WithContext(ctx).Model(&model.Book{}).Where("id <= ?", id).Count(&position).Error
	return int(position), translate(err)
}

// withRelations loads the category and the authors with the same number of queries for
// one book and for many (no N+1).
func withRelations(db *gorm.DB) *gorm.DB {
	return db.Preload("Category").Preload("Authors")
}

// sortAuthors gives the loaded authors a stable order.
func sortAuthors(book model.Book) {
	slices.SortFunc(book.Authors, func(a, b model.Author) int { return a.ID - b.ID })
}
