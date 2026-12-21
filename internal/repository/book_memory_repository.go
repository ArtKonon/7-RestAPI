// Package repository holds the storage interfaces with their in-memory and PostgreSQL
// implementations.
package repository

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"libratrack/internal/model"
)

// InMemoryBookRepository keeps books and authors behind a RWMutex. Records are copied
// deeply on the way in and out, so callers never share memory with the store.
// Ids start at 1 and are never reused.
type InMemoryBookRepository struct {
	mu sync.RWMutex
	// books holds only the ids of the authors; load adds their current records.
	books  map[int]model.Book
	order  []int // ids in ascending order; ids only grow, so appending keeps it sorted
	nextID int
	// authors[n-1] is the author with id n. As in PostgreSQL, an author stays when the
	// last book is deleted.
	authors []model.Author
}

var _ BookRepository = (*InMemoryBookRepository)(nil)

// NewInMemoryBookRepository returns an empty store.
func NewInMemoryBookRepository() *InMemoryBookRepository {
	return &InMemoryBookRepository{
		books:  make(map[int]model.Book),
		nextID: 1,
	}
}

func (r *InMemoryBookRepository) Create(_ context.Context, book model.Book) (model.Book, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	authors, err := r.resolveAuthors(book.Authors)
	if err != nil {
		return model.Book{}, err
	}
	book = cloneBook(book)
	book.Authors = authors
	book.ID = r.nextID
	r.nextID++
	now := time.Now().UTC()
	book.CreatedAt, book.UpdatedAt = now, now
	if book.Status == "" {
		book.Status = model.BookStatusAvailable
	}

	r.books[book.ID] = book
	r.order = append(r.order, book.ID)
	return r.load(book), nil
}

func (r *InMemoryBookRepository) GetByID(_ context.Context, id int) (model.Book, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	book, ok := r.books[id]
	if !ok {
		return model.Book{}, ErrNotFound
	}
	return r.load(book), nil
}

func (r *InMemoryBookRepository) Update(_ context.Context, id int, book model.Book) (model.Book, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	old, ok := r.books[id]
	if !ok {
		return model.Book{}, ErrNotFound
	}
	authors, err := r.resolveAuthors(book.Authors)
	if err != nil {
		return model.Book{}, err
	}
	book = cloneBook(book)
	book.Authors = authors
	book.ID = id
	book.CreatedAt = old.CreatedAt
	book.UpdatedAt = time.Now().UTC()
	if book.Status == "" {
		book.Status = model.BookStatusAvailable
	}

	r.books[id] = book
	return r.load(book), nil
}

func (r *InMemoryBookRepository) Delete(_ context.Context, id int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.books[id]; !ok {
		return ErrNotFound
	}
	delete(r.books, id)
	if i := sort.SearchInts(r.order, id); i < len(r.order) && r.order[i] == id {
		r.order = append(r.order[:i], r.order[i+1:]...)
	}
	return nil
}

// List copies only the books of the requested page.
func (r *InMemoryBookRepository) List(_ context.Context, filter BookFilter) ([]model.Book, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]model.Book, 0)
	skipped := 0
	for _, id := range r.order {
		book := r.books[id]
		if !r.matches(book, filter) {
			continue
		}
		if skipped < filter.Offset {
			skipped++
			continue
		}
		if filter.Limit > 0 && len(out) == filter.Limit {
			break
		}
		out = append(out, r.load(book))
	}
	return out, nil
}

func (r *InMemoryBookRepository) BookPosition(_ context.Context, id int) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return sort.SearchInts(r.order, id+1), nil
}

func (r *InMemoryBookRepository) ListAuthors(_ context.Context, filter AuthorFilter) ([]model.Author, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	titles := r.titlesByAuthor()
	out := make([]model.Author, 0)
	skipped := 0
	for _, author := range r.authors {
		author.Books = titles[author.ID]
		if len(author.Books) == 0 || !matchesAuthor(author, filter.Search) {
			continue
		}
		if skipped < filter.Offset {
			skipped++
			continue
		}
		if filter.Limit > 0 && len(out) == filter.Limit {
			break
		}
		if filter.BookLimit > 0 && len(author.Books) > filter.BookLimit {
			author.Books = author.Books[:filter.BookLimit]
		}
		author.Bio = clonePtr(author.Bio)
		out = append(out, author)
	}
	return out, nil
}

func (r *InMemoryBookRepository) AuthorPosition(_ context.Context, id int) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	position := 0
	for authorID := range r.titlesByAuthor() {
		if authorID <= id {
			position++
		}
	}
	return position, nil
}

func (r *InMemoryBookRepository) GetAuthor(_ context.Context, id int) (model.Author, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if id < 1 || id > len(r.authors) {
		return model.Author{}, ErrNotFound
	}
	author := r.authors[id-1]
	author.Bio = clonePtr(author.Bio)
	return author, nil
}

func (r *InMemoryBookRepository) UpdateAuthor(_ context.Context, id int, name string, bio *string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if id < 1 || id > len(r.authors) {
		return ErrNotFound
	}
	author := &r.authors[id-1]
	author.FullName, author.Bio, author.UpdatedAt = name, normalizeBio(bio), time.Now().UTC()
	return nil
}

// resolveAuthors turns the authors of a book into references that hold only an id, and
// adds the missing records. It follows the rules in the description of BookRepository.
func (r *InMemoryBookRepository) resolveAuthors(authors []model.Author) ([]model.Author, error) {
	for _, author := range authors {
		blank := author.ID == 0 && strings.TrimSpace(author.FullName) == ""
		if blank || author.ID < 0 || author.ID > len(r.authors) {
			return nil, ErrInvalidReference
		}
	}
	refs := make([]model.Author, 0, len(authors))
	for _, author := range authors {
		id := author.ID
		if id == 0 {
			id = r.findOrCreateAuthor(strings.TrimSpace(author.FullName), normalizeBio(author.Bio))
		}
		if !slices.ContainsFunc(refs, func(ref model.Author) bool { return ref.ID == id }) {
			refs = append(refs, model.Author{ID: id})
		}
	}
	return refs, nil
}

// findOrCreateAuthor returns the id of the author with exactly this name. As in
// PostgreSQL, only a given bio replaces the stored one.
func (r *InMemoryBookRepository) findOrCreateAuthor(name string, bio *string) int {
	now := time.Now().UTC()
	for i := range r.authors {
		author := &r.authors[i]
		if author.FullName != name {
			continue
		}
		if bio != nil {
			author.Bio, author.UpdatedAt = bio, now
		}
		return author.ID
	}
	id := len(r.authors) + 1
	r.authors = append(r.authors, model.Author{ID: id, FullName: name, Bio: bio, CreatedAt: now, UpdatedAt: now})
	return id
}

// load returns a copy of a stored book with the current records of its authors.
func (r *InMemoryBookRepository) load(book model.Book) model.Book {
	book = cloneBook(book)
	for i, ref := range book.Authors {
		book.Authors[i] = r.authors[ref.ID-1]
		book.Authors[i].Bio = clonePtr(book.Authors[i].Bio)
	}
	return book
}

// titlesByAuthor returns the id and the title of all books of every author who has
// books, ordered by title.
func (r *InMemoryBookRepository) titlesByAuthor() map[int][]model.Book {
	titles := make(map[int][]model.Book)
	for _, id := range r.order {
		book := r.books[id]
		for _, ref := range book.Authors {
			titles[ref.ID] = append(titles[ref.ID], model.Book{ID: id, Title: book.Title})
		}
	}
	for _, books := range titles {
		sort.SliceStable(books, func(i, j int) bool { return books[i].Title < books[j].Title })
	}
	return titles
}

func (r *InMemoryBookRepository) matches(book model.Book, filter BookFilter) bool {
	if filter.Category != "" && book.Category.Name != filter.Category {
		return false
	}
	if filter.CategoryID > 0 && book.CategoryID != filter.CategoryID {
		return false
	}
	return contains(book.Title, filter.Search) || contains(book.Category.Name, filter.Search) ||
		slices.ContainsFunc(book.Authors, func(ref model.Author) bool {
			return contains(r.authors[ref.ID-1].FullName, filter.Search)
		})
}

func matchesAuthor(author model.Author, search string) bool {
	return contains(author.FullName, search) || (author.Bio != nil && contains(*author.Bio, search)) ||
		slices.ContainsFunc(author.Books, func(book model.Book) bool { return contains(book.Title, search) })
}

// contains reports whether text has search in it, ignoring case. A blank search is in
// every text.
func contains(text, search string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(strings.TrimSpace(search)))
}

// cloneBook returns a copy of book that shares no slices or pointers with it.
func cloneBook(book model.Book) model.Book {
	out := book
	out.Category.Books = nil
	if book.Authors != nil {
		out.Authors = make([]model.Author, len(book.Authors))
		for i, author := range book.Authors {
			author.Bio = clonePtr(author.Bio)
			author.Books = nil
			out.Authors[i] = author
		}
	}
	out.PublishedYear = clonePtr(book.PublishedYear)
	out.Description = clonePtr(book.Description)
	out.Price = clonePtr(book.Price)
	return out
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
