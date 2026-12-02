// Package repository holds the storage interfaces with their in-memory and PostgreSQL
// implementations.
package repository

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"libratrack/internal/model"
)

// InMemoryBookRepository keeps books in a map guarded by a RWMutex. Books are copied
// deeply on the way in and out, so callers never share memory with the store.
// Ids start at 1 and are never reused.
type InMemoryBookRepository struct {
	mu     sync.RWMutex
	books  map[int]model.Book
	order  []int // ids in ascending order; ids only grow, so appending keeps it sorted
	nextID int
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

	book = cloneBook(book)
	book.ID = r.nextID
	r.nextID++
	now := time.Now().UTC()
	book.CreatedAt, book.UpdatedAt = now, now
	if book.Status == "" {
		book.Status = model.BookStatusAvailable
	}

	r.books[book.ID] = book
	r.order = append(r.order, book.ID)
	return cloneBook(book), nil
}

func (r *InMemoryBookRepository) GetByID(_ context.Context, id int) (model.Book, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	book, ok := r.books[id]
	if !ok {
		return model.Book{}, ErrNotFound
	}
	return cloneBook(book), nil
}

func (r *InMemoryBookRepository) Update(_ context.Context, id int, book model.Book) (model.Book, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	old, ok := r.books[id]
	if !ok {
		return model.Book{}, ErrNotFound
	}
	book = cloneBook(book)
	book.ID = id
	book.CreatedAt = old.CreatedAt
	book.UpdatedAt = time.Now().UTC()
	if book.Status == "" {
		book.Status = model.BookStatusAvailable
	}

	r.books[id] = book
	return cloneBook(book), nil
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
		if !matches(book, filter) {
			continue
		}
		if skipped < filter.Offset {
			skipped++
			continue
		}
		if filter.Limit > 0 && len(out) == filter.Limit {
			break
		}
		out = append(out, cloneBook(book))
	}
	return out, nil
}

func (r *InMemoryBookRepository) RenameAuthor(_ context.Context, oldName, newName string, bio *string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	bio = normalizeBio(bio)
	changed := 0
	now := time.Now().UTC()
	for _, id := range r.order {
		book := r.books[id]
		touched := false
		for i := range book.Authors {
			if book.Authors[i].FullName != oldName {
				continue
			}
			// book is a value copy, but its Authors slice is shared with the stored
			// book, so build a fresh slice before changing anything.
			if !touched {
				book = cloneBook(book)
				touched = true
			}
			book.Authors[i].FullName = newName
			book.Authors[i].Bio = clonePtr(bio)
			changed++
		}
		if touched {
			book.UpdatedAt = now
			r.books[id] = book
		}
	}
	return changed, nil
}

func matches(book model.Book, filter BookFilter) bool {
	if filter.Category != "" && book.Category.Name != filter.Category {
		return false
	}
	if filter.CategoryID > 0 && book.CategoryID != filter.CategoryID {
		return false
	}
	if search := strings.ToLower(strings.TrimSpace(filter.Search)); search != "" {
		return strings.Contains(strings.ToLower(book.Title), search) ||
			strings.Contains(strings.ToLower(book.AuthorNames()), search) ||
			strings.Contains(strings.ToLower(book.Category.Name), search)
	}
	return true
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
