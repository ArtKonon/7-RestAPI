package repository

import (
	"context"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"libratrack/internal/model"
)

// AuthorFilter narrows ListWithBooks. Zero values mean "no restriction".
type AuthorFilter struct {
	// Search is a case-insensitive substring of the name, the bio or a book title.
	Search string
	Offset int
	// Limit is the page size; 0 means no limit.
	Limit int
	// BookLimit is how many books to load for every author; 0 means all.
	BookLimit int
}

// AuthorRepository stores authors. Names are not unique: two authors may share one.
type AuthorRepository interface {
	// Create inserts author and fills its id.
	Create(ctx context.Context, author *model.Author) error
	List(ctx context.Context) ([]model.Author, error)
	GetByID(ctx context.Context, id int) (model.Author, error)
	// Update sets the name and the bio of one author. A nil or blank bio removes the
	// biography.
	Update(ctx context.Context, id int, name string, bio *string) error
	// ListWithBooks returns the authors with at least one book that match filter, ordered
	// by id. Author.Books holds the id and the title of the books, ordered by title.
	ListWithBooks(ctx context.Context, filter AuthorFilter) ([]model.Author, error)
	// Position returns the place of an author in the unfiltered ListWithBooks, starting
	// at 1.
	Position(ctx context.Context, id int) (int, error)
}

type gormAuthorRepository struct {
	db *gorm.DB
}

// NewAuthorRepository returns the PostgreSQL implementation of AuthorRepository.
func NewAuthorRepository(db *gorm.DB) AuthorRepository {
	return &gormAuthorRepository{db: db}
}

func (r *gormAuthorRepository) Create(ctx context.Context, author *model.Author) error {
	author.Bio = normalizeBio(author.Bio)
	return translate(r.db.WithContext(ctx).Omit(clause.Associations).Create(author).Error)
}

func (r *gormAuthorRepository) List(ctx context.Context) ([]model.Author, error) {
	out := make([]model.Author, 0)
	if err := r.db.WithContext(ctx).Order("id").Find(&out).Error; err != nil {
		return nil, translate(err)
	}
	return out, nil
}

func (r *gormAuthorRepository) GetByID(ctx context.Context, id int) (model.Author, error) {
	var author model.Author
	if err := r.db.WithContext(ctx).First(&author, id).Error; err != nil {
		return model.Author{}, translate(err)
	}
	return author, nil
}

func (r *gormAuthorRepository) Update(ctx context.Context, id int, name string, bio *string) error {
	result := r.db.WithContext(ctx).Model(&model.Author{}).Where("id = ?", id).Updates(map[string]any{
		"full_name":  name,
		"bio":        normalizeBio(bio),
		"updated_at": time.Now(),
	})
	if result.Error != nil {
		return translate(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// authorHasBooks selects the authors that ListWithBooks shows.
const authorHasBooks = "EXISTS (SELECT 1 FROM book_authors ba WHERE ba.author_id = authors.id)"

func (r *gormAuthorRepository) ListWithBooks(ctx context.Context, filter AuthorFilter) ([]model.Author, error) {
	db := r.db.WithContext(ctx)
	query := db.Where(authorHasBooks).Order("authors.id")
	if pattern := likePattern(filter.Search); pattern != "" {
		query = query.Where(`(LOWER(authors.full_name) LIKE ? OR LOWER(authors.bio) LIKE ?
			OR EXISTS (SELECT 1 FROM book_authors ba JOIN books b ON b.id = ba.book_id
				WHERE ba.author_id = authors.id AND LOWER(b.title) LIKE ?))`, pattern, pattern, pattern)
	}

	authors := make([]model.Author, 0)
	if err := window(query, filter.Offset, filter.Limit).Find(&authors).Error; err != nil {
		return nil, translate(err)
	}
	if err := loadTitles(db, authors, filter.BookLimit); err != nil {
		return nil, translate(err)
	}
	return authors, nil
}

// loadTitles fills Author.Books with one query. It numbers the books of every author, so
// the limit works for each author; a Preload would read all books of all authors.
func loadTitles(db *gorm.DB, authors []model.Author, limit int) error {
	if len(authors) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = math.MaxInt
	}
	ids := make([]int, len(authors))
	byID := make(map[int]*model.Author, len(authors))
	for i := range authors {
		ids[i] = authors[i].ID
		byID[authors[i].ID] = &authors[i]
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
	if err != nil {
		return err
	}
	for _, row := range rows {
		author := byID[row.AuthorID]
		author.Books = append(author.Books, model.Book{ID: row.ID, Title: row.Title})
	}
	return nil
}

func (r *gormAuthorRepository) Position(ctx context.Context, id int) (int, error) {
	var position int64
	err := r.db.WithContext(ctx).Model(&model.Author{}).Where(authorHasBooks).Where("authors.id <= ?", id).Count(&position).Error
	return int(position), translate(err)
}

func normalizeBio(bio *string) *string {
	if bio == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*bio)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
