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

// emptyCatalog returns the stores of books and authors without the demo data, which comes
// back when the transaction of the test is rolled back.
func emptyCatalog(t *testing.T) (repository.BookRepository, repository.AuthorRepository) {
	t.Helper()
	tx := testdb.Tx(t)
	for _, table := range []string{"books", "authors"} {
		if err := tx.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatalf("delete the demo %s: %v", table, err)
		}
	}
	return repository.NewGormBookRepository(tx), repository.NewAuthorRepository(tx)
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
	books, authors := emptyCatalog(t)
	ctx := context.Background()
	bio := "Wrote about a desert planet."
	addBook(t, books, "Dune", model.Author{FullName: "Frank Herbert", Bio: &bio})
	addBook(t, books, "Good Omens", byName("Terry Pratchett"), byName("Neil Gaiman"))
	addBook(t, books, "Mort", byName("Terry Pratchett"))
	addBook(t, books, "100% Go", byName("Alan Donovan"))
	gone := addBook(t, books, "Emma", byName("Jane Austen"))
	if err := books.Delete(ctx, gone.ID); err != nil {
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
			list, err := authors.ListWithBooks(ctx, tt.filter)
			if err != nil {
				t.Fatalf("ListWithBooks: %v", err)
			}
			if got := namesOf(list); !slices.Equal(got, tt.want) {
				t.Fatalf("ListWithBooks = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestListAuthorsLoadsTheFirstBooksByTitle(t *testing.T) {
	books, authors := emptyCatalog(t)
	addBook(t, books, "Mort", byName("Terry Pratchett"))
	addBook(t, books, "Good Omens", byName("Terry Pratchett"), byName("Neil Gaiman"))
	addBook(t, books, "Jingo", byName("Terry Pratchett"))

	for limit, want := range map[int][]string{0: {"Good Omens", "Jingo", "Mort"}, 2: {"Good Omens", "Jingo"}, 5: {"Good Omens", "Jingo", "Mort"}} {
		list, err := authors.ListWithBooks(context.Background(), repository.AuthorFilter{BookLimit: limit})
		if err != nil || len(list) != 2 {
			t.Fatalf("ListWithBooks with BookLimit %d = %v, %v; want two authors", limit, namesOf(list), err)
		}
		var got []string
		for _, book := range list[0].Books {
			got = append(got, book.Title)
		}
		if !slices.Equal(got, want) || len(list[1].Books) != 1 || list[1].Books[0].Title != "Good Omens" {
			t.Fatalf("BookLimit %d: books %v and %+v, want %v and Good Omens", limit, got, list[1].Books, want)
		}
	}
}

func TestUpdateAuthorChangesOneRecord(t *testing.T) {
	books, authors := emptyCatalog(t)
	ctx := context.Background()
	first := addBook(t, books, "Herbs", byName("John Smith")).Authors[0]
	second := addBook(t, books, "Odes", byName("Jon Smith")).Authors[0]
	addBook(t, books, "Elegies", byName("Jon Smith"))
	if first.ID == 0 || second.ID == 0 || first.ID == second.ID {
		t.Fatalf("every author needs an id, got %d and %d", first.ID, second.ID)
	}

	bio := "  A poet.  "
	if err := authors.Update(ctx, second.ID, "John Smith", &bio); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err := authors.GetByID(ctx, second.ID)
	if err != nil || got.FullName != "John Smith" || got.Bio == nil || *got.Bio != "A poet." {
		t.Fatalf("GetByID = %+v, %v; want the new name and the trimmed bio", got, err)
	}
	found, err := books.List(ctx, repository.BookFilter{Search: "john smith"})
	if err != nil || len(found) != 3 {
		t.Fatalf("books by a John Smith = %d, %v; want 3: a new name shows up in every book", len(found), err)
	}
	if namesake := found[0].Authors[0]; namesake.ID != first.ID || namesake.Bio != nil {
		t.Fatalf("the other John Smith changed: %+v", namesake)
	}

	blank := "   "
	if err := authors.Update(ctx, second.ID, "John Smith", &blank); err != nil {
		t.Fatalf("Update with a blank bio: %v", err)
	}
	if got, err := authors.GetByID(ctx, second.ID); err != nil || got.Bio != nil {
		t.Fatalf("a blank bio must remove the biography, got %+v, %v", got, err)
	}

	unknown := second.ID + 1000000
	if err := authors.Update(ctx, unknown, "Nobody", nil); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Update of an unknown id: got %v, want ErrNotFound", err)
	}
	if _, err := authors.GetByID(ctx, unknown); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByID of an unknown id: got %v, want ErrNotFound", err)
	}
}

// A book names its authors by id or by name. A known name gets the existing record, and
// an id keeps the record even when another author has the same name.
func TestBooksReferToAuthorRecords(t *testing.T) {
	books, authors := emptyCatalog(t)
	ctx := context.Background()
	bio := "A botanist."
	first := addBook(t, books, "Herbs", model.Author{FullName: "John Smith", Bio: &bio}).Authors[0]
	again := addBook(t, books, "Trees", byName(" John Smith ")).Authors[0]
	if again.ID != first.ID || again.Bio == nil || *again.Bio != bio {
		t.Fatalf("the same name must give the same record with its bio, got %+v and %+v", first, again)
	}

	second := addBook(t, books, "Odes", byName("Jon Smith")).Authors[0]
	if err := authors.Update(ctx, second.ID, "John Smith", nil); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if book := addBook(t, books, "Elegies", ref(second.ID)); len(book.Authors) != 1 || book.Authors[0].ID != second.ID {
		t.Fatalf("the id must decide between two authors with one name, got %+v", book.Authors)
	}

	for name, author := range map[string]model.Author{"unknown id": ref(second.ID + 1000000), "blank name": byName("  ")} {
		_, err := books.Create(ctx, model.Book{Title: name, ISBN: name, Category: model.Category{Name: "Repo Test Authors"}, Authors: []model.Author{author}})
		if !errors.Is(err, repository.ErrInvalidReference) {
			t.Errorf("%s: got %v, want ErrInvalidReference", name, err)
		}
	}
}

// The web pages use the position to open the page of a long list that shows a record.
func TestPositionsInTheLists(t *testing.T) {
	books, authors := emptyCatalog(t)
	ctx := context.Background()
	var stored []model.Book
	for i := 1; i <= 4; i++ {
		stored = append(stored, addBook(t, books, fmt.Sprintf("Book %d", i), byName(fmt.Sprintf("Author %d", i))))
	}
	// The first book goes, so its author leaves the list too.
	if err := books.Delete(ctx, stored[0].ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	for i, book := range stored[1:] {
		position, err := books.Position(ctx, book.ID)
		if err != nil || position != i+1 {
			t.Errorf("position of %s = %d, %v; want %d", book.Title, position, err, i+1)
		}
		position, err = authors.Position(ctx, book.Authors[0].ID)
		if err != nil || position != i+1 {
			t.Errorf("position of %s = %d, %v; want %d", book.Authors[0].FullName, position, err, i+1)
		}
	}
}
