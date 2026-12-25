package repository_test

import (
	"fmt"
	"slices"
	"testing"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

// emptyCatalog returns a store without the demo data, which comes back when the
// transaction of the test is rolled back.
func emptyCatalog(t *testing.T) *repository.Store {
	t.Helper()
	tx := testdb.Tx(t)
	if err := tx.Exec("DELETE FROM books; DELETE FROM authors").Error; err != nil {
		t.Fatalf("delete the demo data: %v", err)
	}
	return repository.NewStore(tx)
}

func TestAuthorLists(t *testing.T) {
	store := emptyCatalog(t)
	herbert := mustAuthor(t, store, "Frank Herbert", new("Wrote about a Desert planet."))
	mustBook(t, store, "Dune", ref(herbert.ID))
	mustBook(t, store, "Mort", byName("Terry Pratchett"))
	mustBook(t, store, "Good Omens", byName("Terry Pratchett"), byName("Neil Gaiman"))
	mustBook(t, store, "Jingo", byName("Terry Pratchett"))
	mustBook(t, store, "100% Go", byName("Alan Donovan"))
	mustAuthor(t, store, "Jane Austen", nil)

	everyone := []string{"Frank Herbert", "Terry Pratchett", "Neil Gaiman", "Alan Donovan", "Jane Austen"}
	if list, err := store.Authors(t.Context()); err != nil || !slices.Equal(namesOf(list), everyone) {
		t.Fatalf("Authors = %v, %v; want %v", namesOf(list), err, everyone)
	}
	tests := []struct {
		name   string
		filter repository.AuthorFilter
		want   []string
	}{
		{name: "only authors with books, in id order", filter: repository.AuthorFilter{Limit: 9}, want: everyone[:4]},
		{name: "search in names ignores case", filter: repository.AuthorFilter{Search: "PRATCHETT", Limit: 9}, want: []string{"Terry Pratchett"}},
		{name: "search in biographies", filter: repository.AuthorFilter{Search: "desert PLANET", Limit: 9}, want: []string{"Frank Herbert"}},
		{name: "search in book titles", filter: repository.AuthorFilter{Search: "omens", Limit: 9}, want: []string{"Terry Pratchett", "Neil Gaiman"}},
		{name: "wildcards match literally", filter: repository.AuthorFilter{Search: "0%", Limit: 9}, want: []string{"Alan Donovan"}},
		{name: "nothing found", filter: repository.AuthorFilter{Search: "_", Limit: 9}, want: []string{}},
		{name: "offset and limit", filter: repository.AuthorFilter{Offset: 1, Limit: 2}, want: []string{"Terry Pratchett", "Neil Gaiman"}},
		{name: "offset past the end", filter: repository.AuthorFilter{Offset: 9, Limit: 2}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			list, err := store.AuthorsWithBooks(t.Context(), tt.filter)
			if got := namesOf(list); err != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("AuthorsWithBooks = %v, %v; want %v", got, err, tt.want)
			}
		})
	}

	// BookLimit counts the books of every author, in the order of their titles.
	for limit, want := range map[int]string{
		1: "[Dune] [Good Omens] [Good Omens] [100% Go]",
		2: "[Dune] [Good Omens Jingo] [Good Omens] [100% Go]",
		9: "[Dune] [Good Omens Jingo Mort] [Good Omens] [100% Go]",
	} {
		list, err := store.AuthorsWithBooks(t.Context(), repository.AuthorFilter{Limit: 9, BookLimit: limit})
		var titles [4][]string
		for i, author := range list {
			for _, book := range author.Books {
				titles[i] = append(titles[i], book.Title)
			}
		}
		if got := fmt.Sprint(titles); err != nil || got != "["+want+"]" {
			t.Errorf("BookLimit %d: %s, %v; want %s", limit, got, err, want)
		}
	}
}

func TestUpdateAuthorChangesOneRecord(t *testing.T) {
	store := emptyCatalog(t)
	ctx := t.Context()
	first, second := mustAuthor(t, store, "John Smith", nil), mustAuthor(t, store, "Jon Smith", nil)
	mustBook(t, store, "Herbs", ref(first.ID))
	mustBook(t, store, "Odes", ref(second.ID))
	mustBook(t, store, "Elegies", ref(second.ID))

	if err := store.UpdateAuthor(ctx, second.ID, model.Author{FullName: " John Smith ", Bio: new("  A poet.  ")}); err != nil {
		t.Fatalf("UpdateAuthor: %v", err)
	}
	got, err := store.Author(ctx, second.ID)
	if err != nil || got.FullName != "John Smith" || got.Bio == nil || *got.Bio != "A poet." {
		t.Fatalf("Author = %+v, %v; want the new name and the trimmed bio", got, err)
	}
	found, err := store.Books(ctx, repository.BookFilter{Search: "john smith", Limit: 9})
	if err != nil || len(found) != 3 {
		t.Fatalf("books by a John Smith = %d, %v; want 3: a new name shows up in every book", len(found), err)
	}
	if namesake := found[0].Authors[0]; namesake.ID != first.ID || namesake.Bio != nil {
		t.Fatalf("the other John Smith changed: %+v", namesake)
	}

	if err := store.UpdateAuthor(ctx, second.ID, byName("John Smith")); err != nil {
		t.Fatalf("UpdateAuthor without a bio: %v", err)
	}
	if got, err := store.Author(ctx, second.ID); err != nil || got.Bio != nil {
		t.Fatalf("no bio must remove the biography, got %+v, %v", got, err)
	}
}

// The web pages use the position to open the page of a long list that shows a record.
func TestPositionsInTheLists(t *testing.T) {
	store := emptyCatalog(t)
	ctx := t.Context()
	var stored []model.Book
	for i := 1; i <= 4; i++ {
		stored = append(stored, mustBook(t, store, fmt.Sprintf("Book %d", i), byName(fmt.Sprintf("Author %d", i))))
	}
	// The first book goes, so its author leaves the list too.
	if err := store.DeleteBook(ctx, stored[0].ID); err != nil {
		t.Fatalf("DeleteBook: %v", err)
	}
	for i, book := range stored[1:] {
		if position, err := store.BookPosition(ctx, book.ID); err != nil || position != i+1 {
			t.Errorf("position of %s = %d, %v; want %d", book.Title, position, err, i+1)
		}
		author := book.Authors[0]
		if position, err := store.AuthorPosition(ctx, author.ID); err != nil || position != i+1 {
			t.Errorf("position of %s = %d, %v; want %d", author.FullName, position, err, i+1)
		}
	}
}
