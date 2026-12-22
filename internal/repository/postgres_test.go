package repository_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

// attempt runs a call that may fail inside a savepoint. PostgreSQL aborts the whole
// transaction after a failed statement; rolling back to the savepoint keeps it usable.
func attempt(t *testing.T, tx *gorm.DB, call func() error) error {
	t.Helper()
	if err := tx.SavePoint("attempt").Error; err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	err := call()
	if err != nil {
		if rbErr := tx.RollbackTo("attempt").Error; rbErr != nil {
			t.Fatalf("rollback to savepoint: %v", rbErr)
		}
	}
	return err
}

func mustCategory(t *testing.T, tx *gorm.DB, name string) model.Category {
	t.Helper()
	category := model.Category{Name: name}
	if err := repository.NewCategoryRepository(tx).Create(context.Background(), &category); err != nil {
		t.Fatalf("create category %q: %v", name, err)
	}
	return category
}

func mustAuthor(t *testing.T, tx *gorm.DB, name string, bio *string) model.Author {
	t.Helper()
	author := model.Author{FullName: name, Bio: bio}
	if err := repository.NewAuthorRepository(tx).Create(context.Background(), &author); err != nil {
		t.Fatalf("create author %q: %v", name, err)
	}
	return author
}

func mustBook(t *testing.T, books repository.BookRepository, isbn string, categoryID int, authors ...model.Author) model.Book {
	t.Helper()
	book, err := books.Create(context.Background(), model.Book{
		Title: "Book " + isbn, ISBN: isbn, CategoryID: categoryID, Authors: authors,
	})
	if err != nil {
		t.Fatalf("create book %q: %v", isbn, err)
	}
	return book
}

func mustCopy(t *testing.T, tx *gorm.DB, bookID int, inventoryNo, status string) model.Copy {
	t.Helper()
	item := model.Copy{BookID: bookID, InventoryNo: inventoryNo, Status: status}
	if err := repository.NewCopyRepository(tx).Create(context.Background(), &item); err != nil {
		t.Fatalf("create copy %q: %v", inventoryNo, err)
	}
	return item
}

func mustUser(t *testing.T, tx *gorm.DB, email string) model.User {
	t.Helper()
	user := model.User{Email: email, PasswordHash: "hash", Role: model.RoleReader}
	if err := repository.NewUserRepository(tx).Create(context.Background(), &user); err != nil {
		t.Fatalf("create user %q: %v", email, err)
	}
	return user
}

func ref(id int) model.Author { return model.Author{ID: id} }

func TestPostgresBookRepository_CreateWithRelations(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	category := mustCategory(t, tx, "Repo Test Programming")
	second := mustAuthor(t, tx, "Repo Test Kernighan", nil)
	first := mustAuthor(t, tx, "Repo Test Donovan", nil)

	price := 39.99
	created, err := books.Create(ctx, model.Book{
		Title: "The Go Programming Language", ISBN: "repo-test-001", CategoryID: category.ID,
		Authors: []model.Author{ref(first.ID), ref(second.ID)}, Price: &price,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == 0 || created.Status != model.BookStatusAvailable {
		t.Fatalf("Create returned id %d and status %q", created.ID, created.Status)
	}
	if created.Category.Name != category.Name {
		t.Fatalf("category = %q, want %q", created.Category.Name, category.Name)
	}
	if len(created.Authors) != 2 || created.Authors[0].ID != second.ID || created.Authors[1].ID != first.ID {
		t.Fatalf("authors = %+v, want ids %d and %d in id order", created.Authors, second.ID, first.ID)
	}
	if created.Price == nil || *created.Price != price {
		t.Fatalf("price = %v, want %v", created.Price, price)
	}

	got, err := books.GetByID(ctx, created.ID)
	if err != nil || got.ISBN != "repo-test-001" || len(got.Authors) != 2 {
		t.Fatalf("GetByID = %+v, %v", got, err)
	}
	if _, err := books.GetByID(ctx, created.ID+1000000); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByID of an unknown id: got %v, want ErrNotFound", err)
	}
}

func TestPostgresBookRepository_ResolvesNamesAndKeepsBio(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	bio := "Wrote about Arrakis."
	herbert := mustAuthor(t, tx, "Repo Test Herbert", &bio)

	created, err := books.Create(ctx, model.Book{
		Title: "Dune", ISBN: "repo-test-010",
		Category: model.Category{Name: "Repo Test Fiction"},
		Authors:  []model.Author{{FullName: "Repo Test Herbert"}, {FullName: "Repo Test New Author"}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.CategoryID == 0 || created.Category.Name != "Repo Test Fiction" {
		t.Fatalf("category was not created: %+v", created.Category)
	}
	if len(created.Authors) != 2 || created.Authors[0].ID != herbert.ID {
		t.Fatalf("authors = %+v, want the existing author first", created.Authors)
	}
	// The form sends no bio; an existing biography must stay.
	if created.Authors[0].Bio == nil || *created.Authors[0].Bio != bio {
		t.Fatalf("existing bio was changed: %v", created.Authors[0].Bio)
	}

	// The category name is matched without case, so no duplicate category appears.
	again, err := books.Create(ctx, model.Book{
		Title: "Dune Messiah", ISBN: "repo-test-011",
		Category: model.Category{Name: "repo test FICTION"},
		Authors:  []model.Author{{FullName: "Repo Test Herbert"}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if again.CategoryID != created.CategoryID {
		t.Fatalf("category id = %d, want the existing %d", again.CategoryID, created.CategoryID)
	}
}

func TestPostgresBookRepository_CreateErrors(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	category := mustCategory(t, tx, "Repo Test Errors")
	author := mustAuthor(t, tx, "Repo Test Error Author", nil)
	mustBook(t, books, "repo-test-020", category.ID, ref(author.ID))

	tests := []struct {
		name string
		book model.Book
		want error
	}{
		{
			name: "duplicate isbn",
			book: model.Book{Title: "Dup", ISBN: "repo-test-020", CategoryID: category.ID, Authors: []model.Author{ref(author.ID)}},
			want: repository.ErrConflict,
		},
		{
			name: "unknown author id",
			book: model.Book{Title: "Bad", ISBN: "repo-test-021", CategoryID: category.ID, Authors: []model.Author{ref(author.ID), ref(999999999)}},
			want: repository.ErrInvalidReference,
		},
		{
			name: "unknown category id",
			book: model.Book{Title: "Bad", ISBN: "repo-test-022", CategoryID: 999999999, Authors: []model.Author{ref(author.ID)}},
			want: repository.ErrInvalidReference,
		},
		{
			name: "no authors",
			book: model.Book{Title: "Bad", ISBN: "repo-test-023", CategoryID: category.ID},
			want: repository.ErrInvalidReference,
		},
		{
			name: "status outside the CHECK constraint",
			book: model.Book{Title: "Bad", ISBN: "repo-test-024", CategoryID: category.ID, Authors: []model.Author{ref(author.ID)}, Status: "lost"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := attempt(t, tx, func() error {
				_, err := books.Create(ctx, tt.book)
				return err
			})
			if err == nil {
				t.Fatal("Create succeeded, want an error")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("Create error = %v, want %v", err, tt.want)
			}
		})
	}

	// A failed create must not leave a book behind.
	var count int64
	if err := tx.Model(&model.Book{}).Where("isbn LIKE ?", "repo-test-02%").Count(&count).Error; err != nil {
		t.Fatalf("count books: %v", err)
	}
	if count != 1 {
		t.Fatalf("got %d books with the test isbn prefix, want 1", count)
	}
}

func TestPostgresBookRepository_UpdateReplacesFieldsAndAuthors(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	category := mustCategory(t, tx, "Repo Test Update")
	before := mustAuthor(t, tx, "Repo Test Before", nil)
	after := mustAuthor(t, tx, "Repo Test After", nil)
	book := mustBook(t, books, "repo-test-030", category.ID, ref(before.ID))

	price := 12.5
	year := 2015
	updated, err := books.Update(ctx, book.ID, model.Book{
		Title: "Updated", ISBN: "repo-test-030", CategoryID: category.ID,
		Authors: []model.Author{ref(after.ID)}, Status: model.BookStatusCheckedOut,
		Price: &price, PublishedYear: &year,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "Updated" || updated.Status != model.BookStatusCheckedOut {
		t.Fatalf("Update returned %+v", updated)
	}
	if len(updated.Authors) != 1 || updated.Authors[0].ID != after.ID {
		t.Fatalf("authors = %+v, want only %d", updated.Authors, after.ID)
	}
	if updated.Price == nil || *updated.Price != price || updated.PublishedYear == nil || *updated.PublishedYear != year {
		t.Fatalf("price = %v, year = %v", updated.Price, updated.PublishedYear)
	}
	if !updated.CreatedAt.Equal(book.CreatedAt) {
		t.Fatalf("created_at changed from %v to %v", book.CreatedAt, updated.CreatedAt)
	}

	err = attempt(t, tx, func() error {
		_, err := books.Update(ctx, book.ID+1000000, updated)
		return err
	})
	if !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Update of an unknown id: got %v, want ErrNotFound", err)
	}
}

func TestPostgresBookRepository_DeleteCascades(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	copies := repository.NewCopyRepository(tx)
	category := mustCategory(t, tx, "Repo Test Delete")
	author := mustAuthor(t, tx, "Repo Test Delete Author", nil)
	book := mustBook(t, books, "repo-test-040", category.ID, ref(author.ID))
	mustCopy(t, tx, book.ID, "REPO-TEST-040-1", model.CopyStatusAvailable)

	if err := books.Delete(ctx, book.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := books.GetByID(ctx, book.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByID after Delete: got %v, want ErrNotFound", err)
	}
	if _, err := copies.ListByBook(ctx, book.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("ListByBook after Delete: got %v, want ErrNotFound", err)
	}
	var left int64
	tx.Model(&model.Copy{}).Where("book_id = ?", book.ID).Count(&left)
	if left != 0 {
		t.Fatalf("%d copies left after the book was deleted", left)
	}
	tx.Table("book_authors").Where("book_id = ?", book.ID).Count(&left)
	if left != 0 {
		t.Fatalf("%d author links left after the book was deleted", left)
	}
	// The author itself stays: other books may refer to it.
	if _, err := repository.NewAuthorRepository(tx).GetByID(ctx, author.ID); err != nil {
		t.Fatalf("author was deleted with the book: %v", err)
	}
	if err := books.Delete(ctx, book.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("second Delete: got %v, want ErrNotFound", err)
	}
}

// A copy in a reader's hands must stay on record: its book cannot be deleted. When all
// copies are back, the book goes together with its loan history.
func TestPostgresBookRepository_DeleteKeepsActiveLoans(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	loans := repository.NewLoanRepository(tx)
	category := mustCategory(t, tx, "Repo Test Lent")
	author := mustAuthor(t, tx, "Repo Test Lent Author", nil)
	book := mustBook(t, books, "repo-test-045", category.ID, ref(author.ID))
	returned := mustCopy(t, tx, book.ID, "REPO-TEST-045-1", model.CopyStatusAvailable)
	lent := mustCopy(t, tx, book.ID, "REPO-TEST-045-2", model.CopyStatusAvailable)
	user := mustUser(t, tx, "repo-test-lent@example.com")
	due := time.Now().Add(24 * time.Hour)

	old, err := loans.Create(ctx, returned.ID, user.ID, due)
	if err != nil {
		t.Fatalf("lend the first copy: %v", err)
	}
	if _, err := loans.Return(ctx, old.ID); err != nil {
		t.Fatalf("return the first copy: %v", err)
	}
	active, err := loans.Create(ctx, lent.ID, user.ID, due)
	if err != nil {
		t.Fatalf("lend the second copy: %v", err)
	}

	err = attempt(t, tx, func() error { return books.Delete(ctx, book.ID) })
	if !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("Delete with an active loan: got %v, want ErrConflict", err)
	}
	if mine, err := loans.ListByUser(ctx, user.ID); err != nil || len(mine) != 2 {
		t.Fatalf("loans after the refused Delete = %d, %v; want 2", len(mine), err)
	}

	// The rule is in the database, so it covers every way to lose the row.
	err = attempt(t, tx, func() error { return tx.Exec("DELETE FROM users WHERE id = ?", user.ID).Error })
	if err == nil {
		t.Fatal("deleting a user with an active loan must fail")
	}

	if _, err := loans.Return(ctx, active.ID); err != nil {
		t.Fatalf("return the second copy: %v", err)
	}
	if err := books.Delete(ctx, book.ID); err != nil {
		t.Fatalf("Delete after every copy came back: %v", err)
	}
	if mine, err := loans.ListByUser(ctx, user.ID); err != nil || len(mine) != 0 {
		t.Fatalf("loan history after Delete = %d, %v; want 0", len(mine), err)
	}
}

func TestPostgresBookRepository_ListFiltersAndPages(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	category := mustCategory(t, tx, "Repo Test List")
	author := mustAuthor(t, tx, "Repo Test Zelazny", nil)
	var ids []int
	for i := 1; i <= 3; i++ {
		ids = append(ids, mustBook(t, books, fmt.Sprintf("repo-test-05%d", i), category.ID, ref(author.ID)).ID)
	}

	tests := []struct {
		name   string
		filter repository.BookFilter
		want   []int
	}{
		{name: "category id", filter: repository.BookFilter{CategoryID: category.ID}, want: ids},
		{name: "category name is exact", filter: repository.BookFilter{Category: "Repo Test List"}, want: ids},
		{name: "category name is case sensitive", filter: repository.BookFilter{Category: "repo test list"}, want: nil},
		{name: "offset and limit", filter: repository.BookFilter{CategoryID: category.ID, Offset: 1, Limit: 1}, want: ids[1:2]},
		{name: "search by author ignores case", filter: repository.BookFilter{Search: "zelAZNY"}, want: ids},
		{name: "LIKE wildcards match literally", filter: repository.BookFilter{CategoryID: category.ID, Search: "%"}, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := books.List(ctx, tt.filter)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("List returned %d books, want %d", len(got), len(tt.want))
			}
			for i, book := range got {
				if book.ID != tt.want[i] {
					t.Fatalf("book %d has id %d, want %d", i, book.ID, tt.want[i])
				}
				if book.Category.ID != category.ID || len(book.Authors) != 1 {
					t.Fatalf("relations are not loaded: category %+v, authors %+v", book.Category, book.Authors)
				}
			}
		})
	}
}

func TestPostgresCategoryRepository(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	categories := repository.NewCategoryRepository(tx)
	category := mustCategory(t, tx, "Repo Test Category")

	got, err := categories.GetByID(ctx, category.ID)
	if err != nil || got.Name != "Repo Test Category" {
		t.Fatalf("GetByID = %+v, %v", got, err)
	}
	list, err := categories.List(ctx)
	if err != nil || len(list) == 0 || list[len(list)-1].ID != category.ID {
		t.Fatalf("List must end with the new category: %d items, %v", len(list), err)
	}
	if _, err := categories.GetByID(ctx, category.ID+1000000); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByID of an unknown id: got %v, want ErrNotFound", err)
	}

	err = attempt(t, tx, func() error {
		return categories.Create(ctx, &model.Category{Name: "repo test CATEGORY"})
	})
	if !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("Create with the same name in another case: got %v, want ErrConflict", err)
	}
}

func TestPostgresAuthorRepository(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	authors := repository.NewAuthorRepository(tx)
	blank := "   "
	author := mustAuthor(t, tx, "Repo Test Author", &blank)
	if author.ID == 0 || author.Bio != nil {
		t.Fatalf("Create returned %+v; a blank bio must be stored as NULL", author)
	}

	got, err := authors.GetByID(ctx, author.ID)
	if err != nil || got.FullName != "Repo Test Author" {
		t.Fatalf("GetByID = %+v, %v", got, err)
	}
	list, err := authors.List(ctx)
	if err != nil || len(list) == 0 || list[len(list)-1].ID != author.ID {
		t.Fatalf("List must end with the new author: %d items, %v", len(list), err)
	}
	if _, err := authors.GetByID(ctx, author.ID+1000000); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByID of an unknown id: got %v, want ErrNotFound", err)
	}
}

func TestPostgresCopyRepository_CreateListAvailability(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	copies := repository.NewCopyRepository(tx)
	category := mustCategory(t, tx, "Repo Test Copies")
	author := mustAuthor(t, tx, "Repo Test Copy Author", nil)
	book := mustBook(t, books, "repo-test-060", category.ID, ref(author.ID))
	onLoan := mustCopy(t, tx, book.ID, "REPO-TEST-060-1", model.CopyStatusAvailable)
	mustCopy(t, tx, book.ID, "REPO-TEST-060-2", model.CopyStatusAvailable)
	mustCopy(t, tx, book.ID, "REPO-TEST-060-3", model.CopyStatusLost)

	list, err := copies.ListByBook(ctx, book.ID)
	if err != nil || len(list) != 3 || list[0].ID != onLoan.ID {
		t.Fatalf("ListByBook = %d copies, %v; want 3 in id order", len(list), err)
	}

	availability, err := copies.Availability(ctx, book.ID)
	if err != nil || availability.Total != 3 || availability.Available != 2 {
		t.Fatalf("Availability = %+v, %v; want 3 total, 2 available", availability, err)
	}

	user := mustUser(t, tx, "repo-test-copies@example.com")
	if _, err := repository.NewLoanRepository(tx).Create(ctx, onLoan.ID, user.ID, time.Now().Add(24*time.Hour)); err != nil {
		t.Fatalf("lend a copy: %v", err)
	}
	availability, err = copies.Availability(ctx, book.ID)
	if err != nil || availability.Available != 1 {
		t.Fatalf("Availability with an active loan = %+v, %v; want 1 available", availability, err)
	}

	empty := mustBook(t, books, "repo-test-061", category.ID, ref(author.ID))
	availability, err = copies.Availability(ctx, empty.ID)
	if err != nil || availability.Total != 0 || availability.Available != 0 {
		t.Fatalf("Availability of a book without copies = %+v, %v", availability, err)
	}
	if _, err := copies.Availability(ctx, book.ID+1000000); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Availability of an unknown book: got %v, want ErrNotFound", err)
	}

	err = attempt(t, tx, func() error {
		return copies.Create(ctx, &model.Copy{BookID: book.ID, InventoryNo: "REPO-TEST-060-1", Status: model.CopyStatusAvailable})
	})
	if !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("duplicate inventory number: got %v, want ErrConflict", err)
	}
	err = attempt(t, tx, func() error {
		return copies.Create(ctx, &model.Copy{BookID: book.ID + 1000000, InventoryNo: "REPO-TEST-060-9", Status: model.CopyStatusAvailable})
	})
	if !errors.Is(err, repository.ErrInvalidReference) {
		t.Fatalf("copy of an unknown book: got %v, want ErrInvalidReference", err)
	}
}

// Handlers check their input first. When a value still does not fit, the repositories
// must call it invalid instead of returning a raw driver error, which becomes a 500.
func TestPostgresRejectsValuesThatDoNotFit(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	books := repository.NewGormBookRepository(tx)
	categories := repository.NewCategoryRepository(tx)
	category := mustCategory(t, tx, "Repo Test Limits")
	author := mustAuthor(t, tx, "Repo Test Limits Author", nil)
	book := mustBook(t, books, "repo-test-065", category.ID, ref(author.ID))
	price := 1e9 // NUMERIC(10, 2) ends at 99999999.99

	tests := []struct {
		name string
		call func() error
	}{
		{name: "text too long", call: func() error {
			return categories.Create(ctx, &model.Category{Name: strings.Repeat("x", 256)})
		}},
		{name: "null character", call: func() error {
			return categories.Create(ctx, &model.Category{Name: "a\x00b"})
		}},
		{name: "invalid UTF-8", call: func() error {
			return categories.Create(ctx, &model.Category{Name: "\xff"})
		}},
		{name: "number out of range", call: func() error {
			_, err := books.Create(ctx, model.Book{
				Title: "Bad", ISBN: "repo-test-066", CategoryID: category.ID, Authors: []model.Author{ref(author.ID)}, Price: &price,
			})
			return err
		}},
		{name: "CHECK constraint", call: func() error {
			return repository.NewCopyRepository(tx).Create(ctx, &model.Copy{BookID: book.ID, InventoryNo: "REPO-TEST-065-1", Status: "broken"})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := attempt(t, tx, tt.call); !errors.Is(err, repository.ErrInvalidValue) {
				t.Fatalf("got %v, want ErrInvalidValue", err)
			}
		})
	}
}

func TestPostgresUserRepository(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	users := repository.NewUserRepository(tx)
	user := mustUser(t, tx, "repo-test-user@example.com")

	got, err := users.GetByEmail(ctx, "repo-test-user@example.com")
	if err != nil || got.ID != user.ID || got.Role != model.RoleReader {
		t.Fatalf("GetByEmail = %+v, %v", got, err)
	}
	if _, err := users.GetByEmail(ctx, "repo-test-nobody@example.com"); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByEmail of an unknown email: got %v, want ErrNotFound", err)
	}

	promoted, err := users.UpdateRole(ctx, user.ID, model.RoleLibrarian)
	if err != nil || promoted.Role != model.RoleLibrarian {
		t.Fatalf("UpdateRole = %+v, %v", promoted, err)
	}
	if _, err := users.UpdateRole(ctx, user.ID+1000000, model.RoleAdmin); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("UpdateRole of an unknown user: got %v, want ErrNotFound", err)
	}
	err = attempt(t, tx, func() error {
		_, err := users.UpdateRole(ctx, user.ID, "boss")
		return err
	})
	if err == nil {
		t.Fatal("UpdateRole accepted a role outside the CHECK constraint")
	}

	err = attempt(t, tx, func() error {
		return users.Create(ctx, &model.User{Email: "repo-test-user@example.com", PasswordHash: "hash", Role: model.RoleReader})
	})
	if !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("duplicate email: got %v, want ErrConflict", err)
	}
}

func TestPostgresUserRepository_KeepsTheLastAdmin(t *testing.T) {
	db := testdb.Schema(t)
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	first, second := mustUser(t, db, "first@example.com"), mustUser(t, db, "second@example.com")
	setRole := func(id int, role string, want error) {
		t.Helper()
		if _, err := users.UpdateRole(ctx, id, role); !errors.Is(err, want) {
			t.Fatalf("user %d to %s: got %v, want %v", id, role, err, want)
		}
	}

	setRole(first.ID, model.RoleAdmin, nil)
	setRole(first.ID, model.RoleReader, repository.ErrConflict)
	if user, err := users.GetByID(ctx, first.ID); err != nil || user.Role != model.RoleAdmin {
		t.Fatalf("the refused change must keep the role, got %+v, %v", user, err)
	}
	setRole(first.ID, model.RoleAdmin, nil) // no change
	setRole(second.ID, model.RoleLibrarian, nil)
	setRole(second.ID+1000, model.RoleReader, repository.ErrNotFound)

	setRole(second.ID, model.RoleAdmin, nil)
	setRole(first.ID, model.RoleLibrarian, nil)
	setRole(second.ID, model.RoleLibrarian, repository.ErrConflict)
}

// Two admins who demote each other at the same moment must not both succeed.
func TestPostgresUserRepository_ParallelDemotionsKeepAnAdmin(t *testing.T) {
	db := testdb.Schema(t)
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	pair := []model.User{mustUser(t, db, "first@example.com"), mustUser(t, db, "second@example.com")}

	for round := 1; round <= 20; round++ {
		for _, user := range pair {
			if _, err := users.UpdateRole(ctx, user.ID, model.RoleAdmin); err != nil {
				t.Fatalf("round %d: promote user %d: %v", round, user.ID, err)
			}
		}
		start := make(chan struct{})
		results := make(chan error, len(pair))
		for _, user := range pair {
			go func() {
				<-start
				_, err := users.UpdateRole(ctx, user.ID, model.RoleReader)
				results <- err
			}()
		}
		close(start)

		refused := 0
		for range pair {
			if err := <-results; errors.Is(err, repository.ErrConflict) {
				refused++
			} else if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		if refused != 1 {
			t.Fatalf("round %d: %d of 2 demotions were refused, want 1", round, refused)
		}
	}
}

func TestPostgresLoanRepository(t *testing.T) {
	tx := testdb.Tx(t)
	ctx := context.Background()
	loans := repository.NewLoanRepository(tx)
	books := repository.NewGormBookRepository(tx)
	category := mustCategory(t, tx, "Repo Test Loans")
	author := mustAuthor(t, tx, "Repo Test Loan Author", nil)
	book := mustBook(t, books, "repo-test-070", category.ID, ref(author.ID))
	item := mustCopy(t, tx, book.ID, "REPO-TEST-070-1", model.CopyStatusAvailable)
	lost := mustCopy(t, tx, book.ID, "REPO-TEST-070-2", model.CopyStatusLost)
	user := mustUser(t, tx, "repo-test-loans@example.com")
	due := time.Now().Add(14 * 24 * time.Hour)

	loan, err := loans.Create(ctx, item.ID, user.ID, due)
	if err != nil || loan.ID == 0 || loan.ReturnedAt != nil {
		t.Fatalf("Create = %+v, %v", loan, err)
	}

	failures := []struct {
		name   string
		copyID int
		userID int
		want   error
	}{
		{name: "copy already on loan", copyID: item.ID, userID: user.ID, want: repository.ErrConflict},
		{name: "copy is lost", copyID: lost.ID, userID: user.ID, want: repository.ErrConflict},
		{name: "unknown copy", copyID: item.ID + 1000000, userID: user.ID, want: repository.ErrInvalidReference},
	}
	for _, tt := range failures {
		t.Run(tt.name, func(t *testing.T) {
			err := attempt(t, tx, func() error {
				_, err := loans.Create(ctx, tt.copyID, tt.userID, due)
				return err
			})
			if !errors.Is(err, tt.want) {
				t.Fatalf("Create: got %v, want %v", err, tt.want)
			}
		})
	}

	mine, err := loans.ListByUser(ctx, user.ID)
	if err != nil || len(mine) != 1 || mine[0].ID != loan.ID {
		t.Fatalf("ListByUser = %+v, %v", mine, err)
	}

	returned, err := loans.Return(ctx, loan.ID)
	if err != nil || returned.ReturnedAt == nil {
		t.Fatalf("Return = %+v, %v", returned, err)
	}
	if _, err := loans.Return(ctx, loan.ID); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("second Return: got %v, want ErrConflict", err)
	}
	if _, err := loans.Return(ctx, loan.ID+1000000); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Return of an unknown loan: got %v, want ErrNotFound", err)
	}
	// A returned copy can be lent again.
	if _, err := loans.Create(ctx, item.ID, user.ID, due); err != nil {
		t.Fatalf("lend the returned copy again: %v", err)
	}
}

func TestPostgresLoanRepository_List(t *testing.T) {
	db := testdb.Schema(t)
	ctx := context.Background()
	loans := repository.NewLoanRepository(db)
	books := repository.NewGormBookRepository(db)
	category := mustCategory(t, db, "Loan List")
	author := mustAuthor(t, db, "Loan List Author", nil)
	first := mustBook(t, books, "loan-list-1", category.ID, ref(author.ID))
	second := mustBook(t, books, "loan-list-2", category.ID, ref(author.ID))
	one := mustCopy(t, db, first.ID, "LIST-1", model.CopyStatusAvailable)
	two := mustCopy(t, db, second.ID, "LIST-2", model.CopyStatusAvailable)
	ann, bob := mustUser(t, db, "ann@example.com"), mustUser(t, db, "bob@example.com")
	lend := func(item model.Copy, user model.User) int {
		t.Helper()
		loan, err := loans.Create(ctx, item.ID, user.ID, time.Now().Add(24*time.Hour))
		if err != nil {
			t.Fatalf("lend %s to %s: %v", item.InventoryNo, user.Email, err)
		}
		return loan.ID
	}
	finished := lend(one, ann)
	if _, err := loans.Return(ctx, finished); err != nil {
		t.Fatalf("return the first loan: %v", err)
	}
	ofBob, ofAnn := lend(one, bob), lend(two, ann)

	yes, no := true, false
	tests := []struct {
		name   string
		filter repository.LoanFilter
		want   []int
	}{
		{name: "all, in id order", want: []int{finished, ofBob, ofAnn}},
		{name: "active", filter: repository.LoanFilter{Active: &yes}, want: []int{ofBob, ofAnn}},
		{name: "returned", filter: repository.LoanFilter{Active: &no}, want: []int{finished}},
		{name: "history of a copy", filter: repository.LoanFilter{InventoryNo: "LIST-1"}, want: []int{finished, ofBob}},
		{name: "who has the copy", filter: repository.LoanFilter{InventoryNo: "LIST-1", Active: &yes}, want: []int{ofBob}},
		{name: "loans of a reader", filter: repository.LoanFilter{UserEmail: "ann@example.com"}, want: []int{finished, ofAnn}},
		{name: "part of a number", filter: repository.LoanFilter{InventoryNo: "LIST-"}, want: []int{}},
		{name: "unknown reader", filter: repository.LoanFilter{UserEmail: "eve@example.com"}, want: []int{}},
		{name: "second page", filter: repository.LoanFilter{Offset: 1, Limit: 1}, want: []int{ofBob}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := loans.List(ctx, tt.filter)
			if err != nil || got == nil {
				t.Fatalf("List = %v, %v; want a list, not nil", got, err)
			}
			ids := make([]int, 0, len(got))
			for _, loan := range got {
				ids = append(ids, loan.ID)
			}
			if !slices.Equal(ids, tt.want) {
				t.Fatalf("loans %v, want %v", ids, tt.want)
			}
		})
	}

	got, err := loans.List(ctx, repository.LoanFilter{InventoryNo: "LIST-2"})
	if err != nil || len(got) != 1 {
		t.Fatalf("List = %+v, %v; want one loan", got, err)
	}
	loan := got[0]
	if loan.InventoryNo != "LIST-2" || loan.BookTitle != second.Title || loan.UserEmail != "ann@example.com" {
		t.Fatalf("details are %q, %q, %q", loan.InventoryNo, loan.BookTitle, loan.UserEmail)
	}
	if loan.CopyID != two.ID || loan.UserID != ann.ID || loan.LoanedAt.IsZero() || loan.DueAt.IsZero() || loan.ReturnedAt != nil {
		t.Fatalf("the loan itself is incomplete: %+v", loan.Loan)
	}
}
