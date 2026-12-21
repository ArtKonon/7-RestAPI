package repository

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"libratrack/internal/model"
)

// BookFilter narrows List. Zero values mean "no restriction".
type BookFilter struct {
	// Category is an exact, case-sensitive match on the category name.
	Category string
	// CategoryID matches the category by id.
	CategoryID int
	// Search is a case-insensitive substring of the title, an author name or the category.
	Search string
	Offset int
	// Limit is the page size; 0 means no limit.
	Limit int
}

// BookRepository stores books. InMemoryBookRepository backs app.NewRouter and the
// tests, the PostgreSQL implementation backs the server.
//
// On writes the category and the authors of a book are resolved like this: a
// reference with a non-zero ID must point to an existing row (otherwise
// ErrInvalidReference); a reference without an ID is looked up by name and created
// when it does not exist yet.
type BookRepository interface {
	Create(ctx context.Context, book model.Book) (model.Book, error)
	GetByID(ctx context.Context, id int) (model.Book, error)
	// Update replaces every field of the book with the given id.
	Update(ctx context.Context, id int, book model.Book) (model.Book, error)
	// Delete removes the book with its copies and their finished loans. A copy that is
	// still on loan gives ErrConflict.
	Delete(ctx context.Context, id int) error
	// List returns the books that match filter, ordered by id.
	List(ctx context.Context, filter BookFilter) ([]model.Book, error)
	// RenameAuthor sets a new name and bio for the author called oldName (exact match)
	// and returns how many author records changed. In memory an author exists only
	// inside its books, which is why this method lives on the book repository.
	RenameAuthor(ctx context.Context, oldName, newName string, bio *string) (int, error)
}

type gormBookRepository struct {
	db *gorm.DB
}

// NewGormBookRepository returns the PostgreSQL implementation of BookRepository.
func NewGormBookRepository(db *gorm.DB) BookRepository {
	return &gormBookRepository{db: db}
}

// bookAuthor is a row of the book_authors join table. The join rows are written
// explicitly so that GORM never upserts author rows as a side effect.
type bookAuthor struct {
	BookID   int
	AuthorID int
}

func (bookAuthor) TableName() string { return "book_authors" }

// withRelations loads the category and the authors with a constant number of queries,
// whatever the number of books (no N+1).
func withRelations(db *gorm.DB) *gorm.DB {
	return db.Preload("Category").Preload("Authors")
}

func (r *gormBookRepository) Create(ctx context.Context, book model.Book) (model.Book, error) {
	book.ID = 0
	if book.Status == "" {
		book.Status = model.BookStatusAvailable
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := resolveReferences(tx, &book); err != nil {
			return err
		}
		if err := tx.Omit(clause.Associations).Create(&book).Error; err != nil {
			return err
		}
		return linkAuthors(tx, book.ID, book.Authors)
	})
	if err != nil {
		return model.Book{}, translate(err)
	}
	return r.GetByID(ctx, book.ID)
}

func (r *gormBookRepository) GetByID(ctx context.Context, id int) (model.Book, error) {
	var book model.Book
	if err := withRelations(r.db.WithContext(ctx)).First(&book, id).Error; err != nil {
		return model.Book{}, translate(err)
	}
	sortAuthors(&book)
	return book, nil
}

func (r *gormBookRepository) Update(ctx context.Context, id int, book model.Book) (model.Book, error) {
	if book.Status == "" {
		book.Status = model.BookStatusAvailable
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var found int64
		if err := tx.Model(&model.Book{}).Where("id = ?", id).Count(&found).Error; err != nil {
			return err
		}
		if found == 0 {
			return ErrNotFound
		}
		if err := resolveReferences(tx, &book); err != nil {
			return err
		}
		err := tx.Model(&model.Book{}).Where("id = ?", id).Updates(map[string]any{
			"title":          book.Title,
			"isbn":           book.ISBN,
			"category_id":    book.CategoryID,
			"published_year": book.PublishedYear,
			"description":    book.Description,
			"status":         book.Status,
			"price":          book.Price,
			"updated_at":     time.Now(),
		}).Error
		if err != nil {
			return err
		}
		if err := tx.Where("book_id = ?", id).Delete(&bookAuthor{}).Error; err != nil {
			return err
		}
		return linkAuthors(tx, id, book.Authors)
	})
	if err != nil {
		return model.Book{}, translate(err)
	}
	return r.GetByID(ctx, id)
}

func (r *gormBookRepository) Delete(ctx context.Context, id int) error {
	result := r.db.WithContext(ctx).Delete(&model.Book{}, id)
	if errors.Is(result.Error, gorm.ErrForeignKeyViolated) {
		// The trigger trg_loans_keep_active refuses to delete an active loan.
		return ErrConflict
	}
	if result.Error != nil {
		return translate(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormBookRepository) List(ctx context.Context, filter BookFilter) ([]model.Book, error) {
	query := withRelations(r.db.WithContext(ctx)).Model(&model.Book{}).Order("books.id")
	if filter.CategoryID > 0 {
		query = query.Where("books.category_id = ?", filter.CategoryID)
	}
	if filter.Category != "" {
		query = query.Where("books.category_id IN (SELECT id FROM categories WHERE name = ?)", filter.Category)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + likeEscaper.Replace(strings.ToLower(search)) + "%"
		query = query.Where(`(LOWER(books.title) LIKE ?
			OR EXISTS (SELECT 1 FROM categories c WHERE c.id = books.category_id AND LOWER(c.name) LIKE ?)
			OR EXISTS (SELECT 1 FROM book_authors ba JOIN authors a ON a.id = ba.author_id
				WHERE ba.book_id = books.id AND LOWER(a.full_name) LIKE ?))`, pattern, pattern, pattern)
	}
	if filter.Offset > 0 {
		query = query.Offset(filter.Offset)
	}
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	books := make([]model.Book, 0)
	if err := query.Find(&books).Error; err != nil {
		return nil, translate(err)
	}
	for i := range books {
		sortAuthors(&books[i])
	}
	return books, nil
}

func (r *gormBookRepository) RenameAuthor(ctx context.Context, oldName, newName string, bio *string) (int, error) {
	result := r.db.WithContext(ctx).Model(&model.Author{}).Where("full_name = ?", oldName).Updates(map[string]any{
		"full_name":  newName,
		"bio":        normalizeBio(bio),
		"updated_at": time.Now(),
	})
	return int(result.RowsAffected), translate(result.Error)
}

// likeEscaper escapes the LIKE wildcards so that user input matches literally.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func resolveReferences(tx *gorm.DB, book *model.Book) error {
	category, err := resolveCategory(tx, book.CategoryID, book.Category.Name)
	if err != nil {
		return err
	}
	book.CategoryID, book.Category = category.ID, category

	authors, err := resolveAuthors(tx, book.Authors)
	if err != nil {
		return err
	}
	book.Authors = authors
	return nil
}

func resolveCategory(tx *gorm.DB, id int, name string) (model.Category, error) {
	var category model.Category
	if id > 0 {
		err := tx.First(&category, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return category, ErrInvalidReference
		}
		return category, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return category, ErrInvalidReference
	}
	err := tx.Where("LOWER(name) = LOWER(?)", name).First(&category).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return category, err
	}
	// ON CONFLICT DO NOTHING: a concurrent request may have created the same category.
	category = model.Category{Name: name}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&category).Error; err != nil {
		return category, err
	}
	if category.ID != 0 {
		return category, nil
	}
	err = tx.Where("LOWER(name) = LOWER(?)", name).First(&category).Error
	return category, err
}

func resolveAuthors(tx *gorm.DB, refs []model.Author) ([]model.Author, error) {
	if len(refs) == 0 {
		return nil, ErrInvalidReference
	}

	result := make([]model.Author, 0, len(refs))
	seen := make(map[int]bool, len(refs))
	ids := make([]int, 0, len(refs))
	for _, ref := range refs {
		if ref.ID > 0 && !seen[ref.ID] {
			seen[ref.ID] = true
			ids = append(ids, ref.ID)
		}
	}
	if len(ids) > 0 {
		var found []model.Author
		if err := tx.Where("id IN ?", ids).Find(&found).Error; err != nil {
			return nil, err
		}
		if len(found) != len(ids) {
			return nil, ErrInvalidReference
		}
		result = append(result, found...)
	}

	for _, ref := range refs {
		if ref.ID > 0 {
			continue
		}
		name := strings.TrimSpace(ref.FullName)
		if name == "" {
			return nil, ErrInvalidReference
		}
		author, err := findOrCreateAuthor(tx, name, ref.Bio)
		if err != nil {
			return nil, err
		}
		if !seen[author.ID] {
			seen[author.ID] = true
			result = append(result, author)
		}
	}
	return result, nil
}

// findOrCreateAuthor returns the author with exactly this name and creates it when
// missing. The bio of an existing author changes only when a new bio is given, so
// adding a book never erases a biography.
func findOrCreateAuthor(tx *gorm.DB, name string, bio *string) (model.Author, error) {
	bio = normalizeBio(bio)
	var author model.Author
	err := tx.Where("full_name = ?", name).First(&author).Error
	switch {
	case err == nil:
		if bio != nil && (author.Bio == nil || *author.Bio != *bio) {
			author.Bio = bio
			err = tx.Model(&author).Update("bio", bio).Error
		}
		return author, err
	case errors.Is(err, gorm.ErrRecordNotFound):
		author = model.Author{FullName: name, Bio: bio}
		return author, tx.Create(&author).Error
	default:
		return author, err
	}
}

func linkAuthors(tx *gorm.DB, bookID int, authors []model.Author) error {
	if len(authors) == 0 {
		return nil
	}
	rows := make([]bookAuthor, 0, len(authors))
	for _, author := range authors {
		rows = append(rows, bookAuthor{BookID: bookID, AuthorID: author.ID})
	}
	return tx.Create(&rows).Error
}

// sortAuthors gives the preloaded authors a stable order.
func sortAuthors(book *model.Book) {
	sort.Slice(book.Authors, func(i, j int) bool { return book.Authors[i].ID < book.Authors[j].ID })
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
