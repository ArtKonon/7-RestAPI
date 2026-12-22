package repository_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

// onBothStores runs test on the in-memory store and on PostgreSQL. Both start without
// books and authors, and both must follow the same rules.
func onBothStores(t *testing.T, test func(t *testing.T, store repository.BookRepository)) {
	t.Run("memory", func(t *testing.T) { test(t, repository.NewInMemoryBookRepository()) })
	t.Run("postgres", func(t *testing.T) {
		tx := testdb.Tx(t) // the demo data comes back with the rollback
		if err := tx.Exec("DELETE FROM books").Error; err != nil {
			t.Fatalf("delete the demo books: %v", err)
		}
		if err := tx.Exec("DELETE FROM authors").Error; err != nil {
			t.Fatalf("delete the demo authors: %v", err)
		}
		test(t, repository.NewGormBookRepository(tx))
	})
}

// addBook stores a book with the given authors and returns it.
func addBook(t *testing.T, store repository.BookRepository, title string, authors ...model.Author) model.Book {
	t.Helper()
	book, err := store.Create(context.Background(), model.Book{
		Title: title, ISBN: "isbn-" + title, Category: model.Category{Name: "Repo Test Authors"}, Authors: authors,
	})
	if err != nil {
		t.Fatalf("create book %q: %v", title, err)
	}
	return book
}

func byName(name string) model.Author { return model.Author{FullName: name} }

func namesOf(authors []model.Author) []string {
	names := make([]string, 0, len(authors))
	for _, author := range authors {
		names = append(names, author.FullName)
	}
	return names
}

func TestListAuthors(t *testing.T) {
	onBothStores(t, func(t *testing.T, store repository.BookRepository) {
		ctx := context.Background()
		bio := "Wrote about a desert planet."
		addBook(t, store, "Dune", model.Author{FullName: "Frank Herbert", Bio: &bio})
		addBook(t, store, "Good Omens", byName("Terry Pratchett"), byName("Neil Gaiman"))
		addBook(t, store, "Mort", byName("Terry Pratchett"))
		addBook(t, store, "100% Go", byName("Alan Donovan"))
		gone := addBook(t, store, "Emma", byName("Jane Austen"))
		if err := store.Delete(ctx, gone.ID); err != nil {
			t.Fatalf("delete the only book of an author: %v", err)
		}

		tests := []struct {
			name   string
			filter repository.AuthorFilter
			want   []string
		}{
			{name: "only authors with books, in id order", want: []string{"Frank Herbert", "Terry Pratchett", "Neil Gaiman", "Alan Donovan"}},
			{name: "search in names ignores case", filter: repository.AuthorFilter{Search: " PRATCHETT "}, want: []string{"Terry Pratchett"}},
			{name: "search in biographies", filter: repository.AuthorFilter{Search: "desert planet"}, want: []string{"Frank Herbert"}},
			{name: "search in book titles", filter: repository.AuthorFilter{Search: "omens"}, want: []string{"Terry Pratchett", "Neil Gaiman"}},
			{name: "wildcards match literally", filter: repository.AuthorFilter{Search: "0%"}, want: []string{"Alan Donovan"}},
			{name: "nothing found", filter: repository.AuthorFilter{Search: "_"}, want: []string{}},
			{name: "offset and limit", filter: repository.AuthorFilter{Offset: 1, Limit: 2}, want: []string{"Terry Pratchett", "Neil Gaiman"}},
			{name: "offset past the end", filter: repository.AuthorFilter{Offset: 9, Limit: 2}, want: []string{}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				authors, err := store.ListAuthors(ctx, tt.filter)
				if err != nil {
					t.Fatalf("ListAuthors: %v", err)
				}
				if got := namesOf(authors); !slices.Equal(got, tt.want) {
					t.Fatalf("ListAuthors = %v, want %v", got, tt.want)
				}
			})
		}
	})
}

func TestListAuthorsLoadsTheFirstBooksByTitle(t *testing.T) {
	onBothStores(t, func(t *testing.T, store repository.BookRepository) {
		ctx := context.Background()
		addBook(t, store, "Mort", byName("Terry Pratchett"))
		addBook(t, store, "Good Omens", byName("Terry Pratchett"), byName("Neil Gaiman"))
		addBook(t, store, "Jingo", byName("Terry Pratchett"))

		for limit, want := range map[int][]string{0: {"Good Omens", "Jingo", "Mort"}, 2: {"Good Omens", "Jingo"}, 5: {"Good Omens", "Jingo", "Mort"}} {
			authors, err := store.ListAuthors(ctx, repository.AuthorFilter{BookLimit: limit})
			if err != nil || len(authors) != 2 {
				t.Fatalf("ListAuthors with BookLimit %d = %v, %v; want two authors", limit, namesOf(authors), err)
			}
			var got []string
			for _, book := range authors[0].Books {
				got = append(got, book.Title)
			}
			if !slices.Equal(got, want) || len(authors[1].Books) != 1 || authors[1].Books[0].Title != "Good Omens" {
				t.Fatalf("BookLimit %d: books %v and %+v, want %v and Good Omens", limit, got, authors[1].Books, want)
			}
		}
	})
}

func TestUpdateAuthorChangesOneRecord(t *testing.T) {
	onBothStores(t, func(t *testing.T, store repository.BookRepository) {
		ctx := context.Background()
		first := addBook(t, store, "Herbs", byName("John Smith")).Authors[0]
		second := addBook(t, store, "Odes", byName("Jon Smith")).Authors[0]
		addBook(t, store, "Elegies", byName("Jon Smith"))
		if first.ID == 0 || second.ID == 0 || first.ID == second.ID {
			t.Fatalf("every author needs an id, got %d and %d", first.ID, second.ID)
		}

		bio := "  A poet.  "
		if err := store.UpdateAuthor(ctx, second.ID, "John Smith", &bio); err != nil {
			t.Fatalf("UpdateAuthor: %v", err)
		}

		got, err := store.GetAuthor(ctx, second.ID)
		if err != nil || got.FullName != "John Smith" || got.Bio == nil || *got.Bio != "A poet." {
			t.Fatalf("GetAuthor = %+v, %v; want the new name and the trimmed bio", got, err)
		}
		books, err := store.List(ctx, repository.BookFilter{Search: "john smith"})
		if err != nil || len(books) != 3 {
			t.Fatalf("books by a John Smith = %d, %v; want 3: a new name shows up in every book", len(books), err)
		}
		if namesake := books[0].Authors[0]; namesake.ID != first.ID || namesake.Bio != nil {
			t.Fatalf("the other John Smith changed: %+v", namesake)
		}

		blank := "   "
		if err := store.UpdateAuthor(ctx, second.ID, "John Smith", &blank); err != nil {
			t.Fatalf("UpdateAuthor with a blank bio: %v", err)
		}
		if got, err := store.GetAuthor(ctx, second.ID); err != nil || got.Bio != nil {
			t.Fatalf("a blank bio must remove the biography, got %+v, %v", got, err)
		}

		unknown := second.ID + 1000000
		if err := store.UpdateAuthor(ctx, unknown, "Nobody", nil); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("UpdateAuthor of an unknown id: got %v, want ErrNotFound", err)
		}
		if _, err := store.GetAuthor(ctx, unknown); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("GetAuthor of an unknown id: got %v, want ErrNotFound", err)
		}
	})
}

// A book names its authors by id or by name. A known name gets the existing record, and
// an id keeps the record even when another author has the same name.
func TestBooksReferToAuthorRecords(t *testing.T) {
	onBothStores(t, func(t *testing.T, store repository.BookRepository) {
		ctx := context.Background()
		bio := "A botanist."
		first := addBook(t, store, "Herbs", model.Author{FullName: "John Smith", Bio: &bio}).Authors[0]
		again := addBook(t, store, "Trees", byName(" John Smith ")).Authors[0]
		if again.ID != first.ID || again.Bio == nil || *again.Bio != bio {
			t.Fatalf("the same name must give the same record with its bio, got %+v and %+v", first, again)
		}

		second := addBook(t, store, "Odes", byName("Jon Smith")).Authors[0]
		if err := store.UpdateAuthor(ctx, second.ID, "John Smith", nil); err != nil {
			t.Fatalf("UpdateAuthor: %v", err)
		}
		if book := addBook(t, store, "Elegies", ref(second.ID)); len(book.Authors) != 1 || book.Authors[0].ID != second.ID {
			t.Fatalf("the id must decide between two authors with one name, got %+v", book.Authors)
		}

		for name, author := range map[string]model.Author{"unknown id": ref(second.ID + 1000000), "blank name": byName("  ")} {
			_, err := store.Create(ctx, model.Book{Title: name, ISBN: name, Category: model.Category{Name: "Repo Test Authors"}, Authors: []model.Author{author}})
			if !errors.Is(err, repository.ErrInvalidReference) {
				t.Errorf("%s: got %v, want ErrInvalidReference", name, err)
			}
		}
	})
}

// The web pages use the position to open the page of a long list that shows a record.
func TestPositionsInTheLists(t *testing.T) {
	onBothStores(t, func(t *testing.T, store repository.BookRepository) {
		ctx := context.Background()
		var books []model.Book
		for i := 1; i <= 4; i++ {
			books = append(books, addBook(t, store, fmt.Sprintf("Book %d", i), byName(fmt.Sprintf("Author %d", i))))
		}
		// The first book goes, so its author leaves the list too.
		if err := store.Delete(ctx, books[0].ID); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		for i, book := range books[1:] {
			position, err := store.BookPosition(ctx, book.ID)
			if err != nil || position != i+1 {
				t.Errorf("BookPosition of %s = %d, %v; want %d", book.Title, position, err, i+1)
			}
			position, err = store.AuthorPosition(ctx, book.Authors[0].ID)
			if err != nil || position != i+1 {
				t.Errorf("AuthorPosition of %s = %d, %v; want %d", book.Authors[0].FullName, position, err, i+1)
			}
		}
	})
}
