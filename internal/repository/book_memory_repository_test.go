package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

func memoryBook(title, category string, authors ...string) model.Book {
	book := model.Book{Title: title, ISBN: "isbn-" + title, Category: model.Category{Name: category}}
	for _, name := range authors {
		book.Authors = append(book.Authors, model.Author{FullName: name})
	}
	return book
}

func TestInMemoryBookRepository_CRUD(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewInMemoryBookRepository()

	first, err := repo.Create(ctx, memoryBook("Go", "Programming", "Alan Donovan"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if first.ID != 1 || first.Status != model.BookStatusAvailable || first.CreatedAt.IsZero() {
		t.Fatalf("Create returned %+v, want id 1, status available and a creation time", first)
	}

	got, err := repo.GetByID(ctx, first.ID)
	if err != nil || got.Title != "Go" || got.Category.Name != "Programming" {
		t.Fatalf("GetByID = %+v, %v", got, err)
	}

	replacement := memoryBook("Go, 2nd edition", "Programming", "Alan Donovan", "Brian Kernighan")
	replacement.Status = model.BookStatusArchived
	updated, err := repo.Update(ctx, first.ID, replacement)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "Go, 2nd edition" || len(updated.Authors) != 2 || updated.Status != model.BookStatusArchived {
		t.Fatalf("Update returned %+v", updated)
	}
	if !updated.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("Update changed created_at from %v to %v", first.CreatedAt, updated.CreatedAt)
	}

	if err := repo.Delete(ctx, first.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.GetByID(ctx, first.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByID after Delete: got %v, want ErrNotFound", err)
	}
	if _, err := repo.Update(ctx, first.ID, replacement); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Update of a deleted book: got %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, first.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("second Delete: got %v, want ErrNotFound", err)
	}

	next, err := repo.Create(ctx, memoryBook("SICP", "Programming", "Harold Abelson"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if next.ID != 2 {
		t.Fatalf("ids must never be reused: got %d, want 2", next.ID)
	}
}

func TestInMemoryBookRepository_ListFiltersAndPages(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewInMemoryBookRepository()
	for _, book := range []model.Book{
		memoryBook("Go", "Programming", "Alan Donovan"),
		memoryBook("Dune", "Fiction", "Frank Herbert"),
		memoryBook("SICP", "Programming", "Harold Abelson"),
		memoryBook("Emma", "Fiction", "Jane Austen"),
		memoryBook("K&R", "Programming", "Brian Kernighan"),
	} {
		if _, err := repo.Create(ctx, book); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	tests := []struct {
		name   string
		filter repository.BookFilter
		want   []string
	}{
		{name: "everything in id order", filter: repository.BookFilter{}, want: []string{"Go", "Dune", "SICP", "Emma", "K&R"}},
		{name: "category is exact", filter: repository.BookFilter{Category: "Programming"}, want: []string{"Go", "SICP", "K&R"}},
		{name: "category is case sensitive", filter: repository.BookFilter{Category: "programming"}, want: []string{}},
		{name: "search ignores case and matches authors", filter: repository.BookFilter{Search: "AUSTEN"}, want: []string{"Emma"}},
		{name: "offset and limit", filter: repository.BookFilter{Category: "Programming", Offset: 1, Limit: 1}, want: []string{"SICP"}},
		{name: "offset past the end", filter: repository.BookFilter{Offset: 10, Limit: 5}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			books, err := repo.List(ctx, tt.filter)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if books == nil {
				t.Fatal("List must return an empty slice, not nil")
			}
			got := make([]string, 0, len(books))
			for _, book := range books {
				got = append(got, book.Title)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("List = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("List = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestInMemoryBookRepository_DoesNotShareMemory(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewInMemoryBookRepository()

	bio := "original bio"
	input := memoryBook("Go", "Programming", "Alan Donovan")
	input.Authors[0].Bio = &bio
	created, err := repo.Create(ctx, input)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Change the input and the returned value; the stored book must stay the same.
	input.Authors[0].FullName = "changed input"
	bio = "changed bio"
	created.Authors[0].FullName = "changed output"

	got, err := repo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Authors[0].FullName != "Alan Donovan" || *got.Authors[0].Bio != "original bio" {
		t.Fatalf("stored book changed through a shared slice or pointer: %+v", got.Authors[0])
	}
}

func TestInMemoryBookRepository_RenameAuthor(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewInMemoryBookRepository()
	for _, book := range []model.Book{
		memoryBook("Go", "Programming", "Brian Kernighan", "Alan Donovan"),
		memoryBook("K&R", "Programming", "Brian Kernighan"),
		memoryBook("Dune", "Fiction", "Frank Herbert"),
	} {
		if _, err := repo.Create(ctx, book); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	bio := "  Co-author of The C Programming Language.  "
	changed, err := repo.RenameAuthor(ctx, "Brian Kernighan", "Brian W. Kernighan", &bio)
	if err != nil || changed != 2 {
		t.Fatalf("RenameAuthor = %d, %v; want 2, nil", changed, err)
	}
	books, err := repo.List(ctx, repository.BookFilter{Search: "Brian W. Kernighan"})
	if err != nil || len(books) != 2 {
		t.Fatalf("books of the renamed author = %d, %v; want 2", len(books), err)
	}
	for _, author := range books[1].Authors {
		if author.FullName == "Brian W. Kernighan" && (author.Bio == nil || *author.Bio != "Co-author of The C Programming Language.") {
			t.Fatalf("bio was not trimmed and stored: %v", author.Bio)
		}
	}

	changed, err = repo.RenameAuthor(ctx, "Nobody", "Somebody", nil)
	if err != nil || changed != 0 {
		t.Fatalf("RenameAuthor of an unknown author = %d, %v; want 0, nil", changed, err)
	}
}

func TestInMemoryBookRepository_ConcurrentAccess(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewInMemoryBookRepository()
	seed, err := repo.Create(ctx, memoryBook("Seed", "Programming", "Alan Donovan"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, err := repo.Create(ctx, memoryBook("Book", "Fiction", "Frank Herbert")); err != nil {
					t.Errorf("Create: %v", err)
					return
				}
				if _, err := repo.Update(ctx, seed.ID, memoryBook("Seed", "Programming", "Brian Kernighan")); err != nil {
					t.Errorf("Update: %v", err)
					return
				}
				if _, err := repo.List(ctx, repository.BookFilter{Limit: 10}); err != nil {
					t.Errorf("List: %v", err)
					return
				}
				if _, err := repo.RenameAuthor(ctx, "Frank Herbert", "Frank Herbert", nil); err != nil {
					t.Errorf("RenameAuthor: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()

	books, err := repo.List(ctx, repository.BookFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(books) != 1+8*50 {
		t.Fatalf("got %d books, want %d", len(books), 1+8*50)
	}
}
