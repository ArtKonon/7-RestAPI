package repository

import (
	"context"

	"gorm.io/gorm"

	"libratrack/internal/model"
)

// AuthorFilter selects a page of the authors who have books. An empty Search does not
// filter.
type AuthorFilter struct {
	// Search is a part of the name, of the bio or of a book title, in any case.
	Search string
	Offset int
	Limit  int
	// BookLimit is how many books to load for every author.
	BookLimit int
}

// CreateAuthor stores an author.
func (s *Store) CreateAuthor(ctx context.Context, author model.Author) (model.Author, error) {
	if err := author.Normalize(); err != nil {
		return model.Author{}, invalid(err)
	}
	err := s.db.WithContext(ctx).Create(&author).Error
	return author, translate(err)
}

// UpdateAuthor replaces the name and the bio of one author.
func (s *Store) UpdateAuthor(ctx context.Context, id int, author model.Author) error {
	if err := author.Normalize(); err != nil {
		return invalid(err)
	}
	// Select writes an empty bio too.
	result := s.db.WithContext(ctx).Model(&model.Author{}).Where("id = ?", id).Select("full_name", "bio").Updates(author)
	if result.Error == nil && result.RowsAffected == 0 {
		return notFound("author")
	}
	return translate(result.Error)
}

// Author returns one author without the books.
func (s *Store) Author(ctx context.Context, id int) (model.Author, error) {
	return one[model.Author](s.db.WithContext(ctx).Where("id = ?", id), notFound("author"))
}

// Authors returns every author without the books, ordered by id.
func (s *Store) Authors(ctx context.Context) ([]model.Author, error) {
	return all[model.Author](s.db.WithContext(ctx).Order("id"))
}

// hasBooks selects the authors that AuthorsWithBooks shows.
const hasBooks = "EXISTS (SELECT 1 FROM book_authors ba WHERE ba.author_id = authors.id)"

// AuthorsWithBooks returns a page of the authors who have books, ordered by id.
// Author.Books holds the id and the title of the first books, ordered by title.
func (s *Store) AuthorsWithBooks(ctx context.Context, filter AuthorFilter) ([]model.Author, error) {
	db := s.db.WithContext(ctx)
	query := db.Where(hasBooks).Order("id").Offset(filter.Offset).Limit(filter.Limit)
	if filter.Search != "" {
		pattern := likePattern(filter.Search)
		query = query.Where(`(LOWER(full_name) LIKE ? OR LOWER(bio) LIKE ?
			OR EXISTS (SELECT 1 FROM book_authors ba JOIN books b ON b.id = ba.book_id
				WHERE ba.author_id = authors.id AND LOWER(b.title) LIKE ?))`, pattern, pattern, pattern)
	}
	authors, err := all[model.Author](query)
	if err != nil {
		return nil, err
	}
	return authors, translate(loadTitles(db, authors, filter.BookLimit))
}

// loadTitles fills Author.Books with one query. It numbers the books of every author, so
// the limit works for each of them; a Preload would read all books of all authors.
func loadTitles(db *gorm.DB, authors []model.Author, limit int) error {
	ids := make([]int, len(authors))
	for i, author := range authors {
		ids[i] = author.ID
	}
	var rows []struct {
		AuthorID int
		ID       int
		Title    string
	}
	err := db.Raw(`SELECT author_id, id, title
		FROM (
			SELECT ba.author_id, books.id, books.title,
				ROW_NUMBER() OVER (PARTITION BY ba.author_id ORDER BY books.title, books.id) AS place
			FROM book_authors ba JOIN books ON books.id = ba.book_id
			WHERE ba.author_id IN ?) numbered
		WHERE place <= ?
		ORDER BY author_id, place`, ids, limit).Scan(&rows).Error

	books := map[int][]model.Book{}
	for _, row := range rows {
		books[row.AuthorID] = append(books[row.AuthorID], model.Book{ID: row.ID, Title: row.Title})
	}
	for i := range authors {
		authors[i].Books = books[authors[i].ID]
	}
	return err
}

// AuthorPosition returns the place of an author in the list of all authors who have
// books, starting at 1.
func (s *Store) AuthorPosition(ctx context.Context, id int) (int, error) {
	var position int64
	err := s.db.WithContext(ctx).Model(&model.Author{}).Where(hasBooks).Where("id <= ?", id).Count(&position).Error
	return int(position), translate(err)
}
