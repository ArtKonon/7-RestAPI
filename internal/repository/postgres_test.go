package repository_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

func ref(id int) model.Author         { return model.Author{ID: id} }
func byName(name string) model.Author { return model.Author{FullName: name} }

// newBook returns a valid book. Its title is its ISBN too.
func newBook(title string, authors ...model.Author) model.Book {
	return model.Book{Title: title, ISBN: title, Category: model.Category{Name: "Repo Test"}, Authors: authors}
}

func mustBook(t *testing.T, store *repository.Store, title string, authors ...model.Author) model.Book {
	t.Helper()
	book, err := store.CreateBook(t.Context(), newBook(title, authors...))
	if err != nil {
		t.Fatalf("create the book %q: %v", title, err)
	}
	return book
}

func mustAuthor(t *testing.T, store *repository.Store, name string, bio *string) model.Author {
	t.Helper()
	author, err := store.CreateAuthor(t.Context(), model.Author{FullName: name, Bio: bio})
	if err != nil {
		t.Fatalf("create the author %q: %v", name, err)
	}
	return author
}

func mustCopy(t *testing.T, store *repository.Store, bookID int, inventoryNo, status string) model.Copy {
	t.Helper()
	item, err := store.CreateCopy(t.Context(), model.Copy{BookID: bookID, InventoryNo: inventoryNo, Status: status})
	if err != nil {
		t.Fatalf("create the copy %q: %v", inventoryNo, err)
	}
	return item
}

func mustUser(t *testing.T, store *repository.Store, email, role string) model.User {
	t.Helper()
	user, err := store.CreateUser(t.Context(), model.User{Email: email, PasswordHash: "hash", Role: role})
	if err != nil {
		t.Fatalf("create the user %q: %v", email, err)
	}
	return user
}

func mustLoan(t *testing.T, store *repository.Store, copyID, userID int) model.Loan {
	t.Helper()
	loan, err := store.CreateLoan(t.Context(), copyID, userID, time.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatalf("lend copy %d to user %d: %v", copyID, userID, err)
	}
	return loan
}

func mustReturn(t *testing.T, store *repository.Store, loan model.Loan) {
	t.Helper()
	returned, err := store.ReturnLoan(t.Context(), loan.ID)
	if err != nil || returned.ID != loan.ID || returned.ReturnedAt == nil {
		t.Fatalf("return loan %d: %+v, %v", loan.ID, returned, err)
	}
}

func namesOf(authors []model.Author) []string {
	names := make([]string, 0, len(authors))
	for _, author := range authors {
		names = append(names, author.FullName)
	}
	return names
}

// written returns the fields of a book that a client can write, as JSON.
func written(book model.Book) string {
	out, _ := json.Marshal([]any{
		book.Title, book.ISBN, book.Category.Name, namesOf(book.Authors),
		book.Status, book.PublishedYear, book.Description, book.Price,
	})
	return string(out)
}

func TestCreateBook(t *testing.T) {
	store := repository.NewStore(testdb.Tx(t))
	category, err := store.CreateCategory(t.Context(), model.Category{Name: "Repo Test Programming"})
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	first := mustAuthor(t, store, "Repo Test Kernigan", nil)
	second := mustAuthor(t, store, "Repo Test Donovan", nil)
	// An update moves the row, so the order in the table is not the order of the ids.
	if err := store.UpdateAuthor(t.Context(), first.ID, byName("Repo Test Kernighan")); err != nil {
		t.Fatalf("UpdateAuthor: %v", err)
	}

	created, err := store.CreateBook(t.Context(), model.Book{
		Title: "The Go Programming Language", ISBN: "repo-test-001", CategoryID: category.ID,
		Authors: []model.Author{ref(second.ID), ref(first.ID)}, PublishedYear: new(2015), Price: new(39.99),
	})
	if err != nil {
		t.Fatalf("CreateBook: %v", err)
	}
	// The status has a default, and the authors are in the order of their ids.
	want := `["The Go Programming Language","repo-test-001","Repo Test Programming",` +
		`["Repo Test Kernighan","Repo Test Donovan"],"available",2015,null,39.99]`
	if got := written(created); got != want {
		t.Fatalf("CreateBook = %s, want %s", got, want)
	}
	got, err := store.Book(t.Context(), created.ID)
	list, listErr := store.Books(t.Context(), repository.BookFilter{Search: created.Title, Limit: 9})
	if err := errors.Join(err, listErr); err != nil || !reflect.DeepEqual(got, created) || !reflect.DeepEqual(list, []model.Book{created}) {
		t.Fatalf("Book = %+v and Books = %+v, %v; want %+v", got, list, err, created)
	}
}

// A book names its category and its authors by id or by name. A known name gives the stored
// record, and an id keeps the record even when another author has the same name.
func TestBooksFindTheirCategoryAndAuthors(t *testing.T) {
	store := repository.NewStore(testdb.Tx(t))
	first := mustAuthor(t, store, "Repo Test Smith", new("A botanist."))
	second := mustAuthor(t, store, "Repo Test Smith", nil)

	herbs := mustBook(t, store, "Herbs", byName(" Repo Test Smith "), byName("Repo Test New"))
	if !slices.Equal(namesOf(herbs.Authors), []string{"Repo Test Smith", "Repo Test New"}) || herbs.Authors[0].ID != first.ID {
		t.Fatalf("authors %+v, want the first Smith and a new author", herbs.Authors)
	}
	if bio := herbs.Authors[0].Bio; bio == nil || *bio != "A botanist." {
		t.Fatalf("a book must not change the bio of a known author, got %v", bio)
	}

	odes := newBook("Odes", ref(second.ID), ref(second.ID))
	odes.Category.Name = "repo TEST"
	stored, err := store.CreateBook(t.Context(), odes)
	if err != nil || stored.CategoryID != herbs.CategoryID {
		t.Fatalf("category %+v, %v; want the known one: names differ only in case", stored.Category, err)
	}
	if len(stored.Authors) != 1 || stored.Authors[0].ID != second.ID {
		t.Fatalf("authors %+v, want only the second Smith", stored.Authors)
	}
}

func TestUpdateBookReplacesEveryField(t *testing.T) {
	store := repository.NewStore(testdb.Tx(t))
	book := mustBook(t, store, "repo-test-update", byName("Repo Test Before"))
	full := newBook("repo-test-updated", byName("Repo Test After"))
	full.Title, full.Category.Name, full.Status = "Updated", "Repo Test Other", model.BookStatusCheckedOut
	full.PublishedYear, full.Description, full.Price = new(2015), new("About updates."), new(12.5)
	plain := newBook("repo-test-plain", byName("Repo Test After")) // clears the optional fields
	plain.Status = model.BookStatusAvailable

	for _, change := range []model.Book{full, plain} {
		updated, err := store.UpdateBook(t.Context(), book.ID, change)
		if err != nil || written(updated) != written(change) {
			t.Fatalf("UpdateBook = %s, %v; want %s", written(updated), err, written(change))
		}
		if updated.ID != book.ID || !updated.CreatedAt.Equal(book.CreatedAt) {
			t.Fatalf("id %d created at %v, want %d and %v", updated.ID, updated.CreatedAt, book.ID, book.CreatedAt)
		}
	}
}

// A copy in the hands of a reader must stay on record: its book cannot be deleted. When all
// copies are back, the book goes with its copies and their loans. The authors stay.
func TestDeleteBook(t *testing.T) {
	db := testdb.Schema(t)
	store := repository.NewStore(db)
	ctx := t.Context()
	book := mustBook(t, store, "Lent", byName("Ann"))
	user := mustUser(t, store, "reader@example.com", model.RoleReader)
	mustReturn(t, store, mustLoan(t, store, mustCopy(t, store, book.ID, "LENT-1", "").ID, user.ID))
	active := mustLoan(t, store, mustCopy(t, store, book.ID, "LENT-2", "").ID, user.ID)

	if err := store.DeleteBook(ctx, book.ID); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("DeleteBook with an active loan: got %v, want ErrConflict", err)
	}
	if loans, err := store.UserLoans(ctx, user.ID); err != nil || len(loans) != 2 {
		t.Fatalf("loans after the refused DeleteBook: %+v, %v; want 2", loans, err)
	}
	// The rule is in the database, so it covers every way to lose the loan.
	if err := db.Exec("DELETE FROM users WHERE id = ?", user.ID).Error; err == nil {
		t.Fatal("a user with an active loan was deleted")
	}

	mustReturn(t, store, active)
	if err := store.DeleteBook(ctx, book.ID); err != nil {
		t.Fatalf("DeleteBook after every copy came back: %v", err)
	}
	var left int
	db.Raw(`SELECT (SELECT COUNT(*) FROM books WHERE id = @id) + (SELECT COUNT(*) FROM copies WHERE book_id = @id)
		+ (SELECT COUNT(*) FROM book_authors WHERE book_id = @id) + (SELECT COUNT(*) FROM loans)`, map[string]any{"id": book.ID}).Scan(&left)
	if left != 0 {
		t.Fatalf("%d rows of the book are left", left)
	}
	if _, err := store.Author(ctx, book.Authors[0].ID); err != nil {
		t.Fatalf("the author went away with the book: %v", err)
	}
}

func TestBooksFiltersAndPages(t *testing.T) {
	store := repository.NewStore(testdb.Tx(t))
	var ids []int
	var category int
	for _, title := range []string{"Repo-Test-A", "Repo-Test-B", "Repo-Test-C"} {
		book := mustBook(t, store, title, byName("Repo Test Zelazny"))
		ids, category = append(ids, book.ID), book.CategoryID
	}
	tests := []struct {
		name   string
		filter repository.BookFilter
		want   []int
	}{
		{name: "category id", filter: repository.BookFilter{CategoryID: category, Limit: 9}, want: ids},
		{name: "offset and limit", filter: repository.BookFilter{CategoryID: category, Offset: 1, Limit: 1}, want: ids[1:2]},
		{name: "search by title", filter: repository.BookFilter{Search: "test-B", Limit: 9}, want: ids[1:2]},
		{name: "search by author", filter: repository.BookFilter{Search: "zelAZNY", Limit: 9}, want: ids},
		{name: "search by category", filter: repository.BookFilter{Search: "rePO tESt", Limit: 9}, want: ids},
		{name: "wildcards match literally", filter: repository.BookFilter{CategoryID: category, Search: "%", Limit: 9}, want: []int{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			books, err := store.Books(t.Context(), tt.filter)
			if err != nil || books == nil {
				t.Fatalf("Books = %v, %v; want a list, not nil", books, err)
			}
			got := make([]int, 0, len(books))
			for _, book := range books {
				got = append(got, book.ID)
				if book.Category.ID != category || len(book.Authors) != 1 {
					t.Fatalf("relations are not loaded: category %+v, authors %+v", book.Category, book.Authors)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("books %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCategories(t *testing.T) {
	store := repository.NewStore(testdb.Tx(t))
	created, err := store.CreateCategory(t.Context(), model.Category{Name: " Repo Test Shelf "})
	if err != nil || created.Name != "Repo Test Shelf" {
		t.Fatalf("CreateCategory = %+v, %v; want the trimmed name", created, err)
	}
	if got, err := store.Category(t.Context(), created.ID); err != nil || got.Name != created.Name {
		t.Fatalf("Category = %+v, %v; want %+v", got, err, created)
	}
	if list, err := store.Categories(t.Context()); err != nil || len(list) < 2 || list[len(list)-1].ID != created.ID {
		t.Fatalf("Categories = %+v, %v; want the new category at the end", list, err)
	}
}

func TestCopiesAndAvailability(t *testing.T) {
	store := repository.NewStore(testdb.Tx(t))
	ctx := t.Context()
	book := mustBook(t, store, "repo-test-copies", byName("Repo Test Author"))
	other := mustBook(t, store, "repo-test-no-copies", byName("Repo Test Author"))
	onLoan := mustCopy(t, store, book.ID, "REPO-TEST-1", "") // no status means available
	mustCopy(t, store, book.ID, "REPO-TEST-2", model.CopyStatusAvailable)
	mustCopy(t, store, book.ID, "REPO-TEST-3", model.CopyStatusLost)
	check := func(id int, want model.Availability) {
		t.Helper()
		if got, err := store.Availability(ctx, id); err != nil || got != want {
			t.Fatalf("Availability = %+v, %v; want %+v", got, err, want)
		}
	}

	list, err := store.Copies(ctx, book.ID)
	if err != nil || len(list) != 3 || list[0].ID != onLoan.ID || list[0].Status != model.CopyStatusAvailable {
		t.Fatalf("Copies = %+v, %v; want 3 in the order of their ids", list, err)
	}
	check(book.ID, model.Availability{BookID: book.ID, TotalCopies: 3, AvailableCopies: 2})
	loan := mustLoan(t, store, onLoan.ID, mustUser(t, store, "repo-test-copies@example.com", model.RoleReader).ID)
	check(book.ID, model.Availability{BookID: book.ID, TotalCopies: 3, AvailableCopies: 1})
	mustReturn(t, store, loan)
	check(book.ID, model.Availability{BookID: book.ID, TotalCopies: 3, AvailableCopies: 2})

	if list, err := store.Copies(ctx, other.ID); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("Copies of a book without copies = %v, %v; want an empty list, not nil", list, err)
	}
	check(other.ID, model.Availability{BookID: other.ID})
}

func TestUsers(t *testing.T) {
	store := repository.NewStore(testdb.Tx(t))
	mustUser(t, store, "repo-test-first@example.com", model.RoleReader)
	user := mustUser(t, store, "repo-test-second@example.com", model.RoleReader)

	byID, idErr := store.User(t.Context(), user.ID)
	byEmail, emailErr := store.UserByEmail(t.Context(), user.Email)
	if err := errors.Join(idErr, emailErr); err != nil || byID != byEmail || byID.ID != user.ID || byID.PasswordHash != "hash" {
		t.Fatalf("User = %+v and UserByEmail = %+v, %v; want %+v", byID, byEmail, err, user)
	}
	if list, err := store.Users(t.Context()); err != nil || len(list) == 0 || list[len(list)-1] != byID {
		t.Fatalf("Users = %+v, %v; want the new account at the end", list, err)
	}
}

func TestUpdateRoleKeepsTheLastAdmin(t *testing.T) {
	store := repository.NewStore(testdb.Schema(t))
	first := mustUser(t, store, "first@example.com", model.RoleReader)
	second := mustUser(t, store, "second@example.com", model.RoleReader)
	setRole := func(id int, role string, want error) {
		t.Helper()
		user, err := store.UpdateRole(t.Context(), id, role)
		if !errors.Is(err, want) || (want == nil && user.Role != role) {
			t.Fatalf("user %d to %s: got %+v, %v; want %v", id, role, user, err, want)
		}
	}

	setRole(first.ID, model.RoleLibrarian, nil) // there is no admin yet, so this is not the last one
	setRole(first.ID, model.RoleAdmin, nil)
	setRole(first.ID, model.RoleReader, repository.ErrConflict)
	if user, err := store.User(t.Context(), first.ID); err != nil || user.Role != model.RoleAdmin {
		t.Fatalf("the refused change must keep the role, got %+v, %v", user, err)
	}
	setRole(first.ID, model.RoleAdmin, nil) // no change
	setRole(second.ID, model.RoleLibrarian, nil)
	setRole(second.ID+1000, model.RoleReader, repository.ErrNotFound)

	setRole(second.ID, model.RoleAdmin, nil)
	setRole(first.ID, model.RoleLibrarian, nil)
	setRole(second.ID, model.RoleLibrarian, repository.ErrConflict)
}

func TestLoans(t *testing.T) {
	store := repository.NewStore(testdb.Schema(t))
	ctx := t.Context()
	first, second := mustBook(t, store, "One", byName("Ann")), mustBook(t, store, "Two", byName("Ann"))
	one, two := mustCopy(t, store, first.ID, "LIST-1", ""), mustCopy(t, store, second.ID, "LIST-2", "")
	ann := mustUser(t, store, "ann@example.com", model.RoleReader)
	bob := mustUser(t, store, "bob@example.com", model.RoleReader)
	finished := mustLoan(t, store, one.ID, ann.ID)
	mustReturn(t, store, finished)
	ofBob, ofAnn := mustLoan(t, store, one.ID, bob.ID), mustLoan(t, store, two.ID, ann.ID) // a returned copy can be lent again

	tests := []struct {
		name   string
		filter repository.LoanFilter
		want   []int
	}{
		{name: "all, in id order", filter: repository.LoanFilter{Limit: 9}, want: []int{finished.ID, ofBob.ID, ofAnn.ID}},
		{name: "active", filter: repository.LoanFilter{Active: new(true), Limit: 9}, want: []int{ofBob.ID, ofAnn.ID}},
		{name: "returned", filter: repository.LoanFilter{Active: new(false), Limit: 9}, want: []int{finished.ID}},
		{name: "history of a copy", filter: repository.LoanFilter{InventoryNo: "LIST-1", Limit: 9}, want: []int{finished.ID, ofBob.ID}},
		{name: "who has the copy", filter: repository.LoanFilter{InventoryNo: "LIST-1", Active: new(true), Limit: 9}, want: []int{ofBob.ID}},
		{name: "loans of a reader", filter: repository.LoanFilter{UserEmail: "ann@example.com", Limit: 9}, want: []int{finished.ID, ofAnn.ID}},
		{name: "part of a number", filter: repository.LoanFilter{InventoryNo: "LIST-", Limit: 9}, want: []int{}},
		{name: "unknown reader", filter: repository.LoanFilter{UserEmail: "eve@example.com", Limit: 9}, want: []int{}},
		{name: "second page", filter: repository.LoanFilter{Offset: 1, Limit: 1}, want: []int{ofBob.ID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loans, err := store.Loans(ctx, tt.filter)
			if err != nil || loans == nil {
				t.Fatalf("Loans = %v, %v; want a list, not nil", loans, err)
			}
			got := make([]int, 0, len(loans))
			for _, loan := range loans {
				got = append(got, loan.ID)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("loans %v, want %v", got, tt.want)
			}
		})
	}

	mine, err := store.UserLoans(ctx, ann.ID)
	if err != nil || len(mine) != 2 || mine[0].ID != finished.ID || mine[0].ReturnedAt == nil || mine[1].ReturnedAt != nil {
		t.Fatalf("UserLoans = %+v, %v; want the finished and the active loan", mine, err)
	}
	details, err := store.Loans(ctx, repository.LoanFilter{InventoryNo: "LIST-2", Limit: 9})
	if err != nil || len(details) != 1 {
		t.Fatalf("Loans = %+v, %v; want one loan", details, err)
	}
	want := model.LoanDetails{Loan: mine[1], InventoryNo: "LIST-2", BookTitle: "Two", UserEmail: "ann@example.com"}
	if details[0] != want || want.CopyID != two.ID || want.UserID != ann.ID || !want.DueAt.After(want.LoanedAt) {
		t.Fatalf("details %+v, want %+v", details[0], want)
	}
}

// errorOf returns the error of a call and drops the result.
func errorOf[T any](_ T, err error) error { return err }

// The API and the pages show the text of an error, and its kind decides the HTTP status. The
// first column is a rule of the schema or a description. The test compares the rules with
// the database, so a new migration cannot add a rule without a text.
func TestErrorsForTheClient(t *testing.T) {
	db := testdb.Schema(t)
	store := repository.NewStore(db)
	ctx := t.Context()
	ann := mustAuthor(t, store, "Ann", nil)
	book, other := mustBook(t, store, "Taken", ref(ann.ID)), mustBook(t, store, "Other", ref(ann.ID))
	lent, lost := mustCopy(t, store, book.ID, "LENT", ""), mustCopy(t, store, book.ID, "LOST", model.CopyStatusLost)
	free := mustCopy(t, store, book.ID, "FREE", "")
	reader := mustUser(t, store, "reader@example.com", model.RoleReader)
	admin := mustUser(t, store, "admin@example.com", model.RoleAdmin)
	returned := mustLoan(t, store, free.ID, reader.ID)
	mustReturn(t, store, returned)
	mustLoan(t, store, lent.ID, reader.ID)

	const (
		unknown    = 999999999
		isbnTaken  = "a book with this ISBN already exists"
		nameTaken  = "a category with this name already exists"
		notForLoan = "copy is not available for loan"
		doesNotFit = "a value is too long, out of range or has characters that cannot be stored"
	)
	conflict, reference := repository.ErrConflict, repository.ErrInvalidReference
	invalid, missing := repository.ErrInvalidValue, repository.ErrNotFound
	tomorrow, yesterday := time.Now().AddDate(0, 0, 1), time.Now().AddDate(0, 0, -1)
	// with returns a new valid book with one change.
	with := func(change func(*model.Book)) model.Book {
		book := newBook("New", ref(ann.ID))
		change(&book)
		return book
	}
	countRows := func() (total int) {
		db.Raw(`SELECT (SELECT COUNT(*) FROM books) + (SELECT COUNT(*) FROM book_authors) + (SELECT COUNT(*) FROM authors)
			+ (SELECT COUNT(*) FROM categories) + (SELECT COUNT(*) FROM copies) + (SELECT COUNT(*) FROM users) + (SELECT COUNT(*) FROM loans)`).Scan(&total)
		return total
	}

	before := countRows()
	tests := []struct {
		name string
		err  error
		kind error
		text string
	}{
		{"books_isbn_key", errorOf(store.CreateBook(ctx, newBook("Taken", byName("New Author")))), conflict, isbnTaken},
		{"change to a used ISBN", errorOf(store.UpdateBook(ctx, other.ID, newBook("Taken", ref(ann.ID)))), conflict, isbnTaken},
		{"categories_name_key", errorOf(store.CreateCategory(ctx, model.Category{Name: "Repo Test"})), conflict, nameTaken},
		{"uq_categories_name_lower", errorOf(store.CreateCategory(ctx, model.Category{Name: "repo TEST"})), conflict, nameTaken},
		{"copies_inventory_no_key", errorOf(store.CreateCopy(ctx, model.Copy{BookID: other.ID, InventoryNo: "LENT"})), conflict, "a copy with this inventory number already exists"},
		{"users_email_key", errorOf(store.CreateUser(ctx, model.User{Email: reader.Email, Role: model.RoleReader})), conflict, "an account with this email already exists"},
		{"uq_loans_active_copy", errorOf(store.CreateLoan(ctx, lent.ID, admin.ID, tomorrow)), conflict, notForLoan},
		{"lost copy", errorOf(store.CreateLoan(ctx, lost.ID, reader.ID, tomorrow)), conflict, notForLoan},
		{"second return", errorOf(store.ReturnLoan(ctx, returned.ID)), conflict, "loan was already returned"},
		{"trg_loans_keep_active", store.DeleteBook(ctx, book.ID), conflict, "a copy of this book is on loan. Take it back before you delete the book"},
		{"last admin", errorOf(store.UpdateRole(ctx, admin.ID, model.RoleReader)), conflict, "this is the last administrator, make another account admin first"},
		{"old session version", errorOf(store.SetPassword(ctx, model.User{ID: reader.ID, SessionVersion: 1}, "new hash")), conflict, "the account has changed at the same moment. Try again"},

		{"fk_books_category", errorOf(store.CreateBook(ctx, with(func(b *model.Book) { b.CategoryID = unknown }))), reference, "category does not exist"},
		{"fk_book_authors_author", errorOf(store.CreateBook(ctx, newBook("New", ref(ann.ID), ref(unknown)))), reference, "author does not exist"},
		{"change to an unknown author", errorOf(store.UpdateBook(ctx, book.ID, newBook("New", ref(unknown)))), reference, "author does not exist"},
		{"fk_loans_copy", errorOf(store.CreateLoan(ctx, unknown, reader.ID, tomorrow)), reference, "copy does not exist"},
		{"fk_loans_user", errorOf(store.CreateLoan(ctx, free.ID, unknown, tomorrow)), reference, "user does not exist"},

		{"chk_books_status", errorOf(store.CreateBook(ctx, with(func(b *model.Book) { b.Status = "lost" }))), invalid, "status must be one of available, checked_out, archived"},
		{"chk_books_price", errorOf(store.CreateBook(ctx, with(func(b *model.Book) { b.Price = new(-1.0) }))), invalid, "price must be a number from 0 to 99999999.99"},
		{"chk_copies_status", errorOf(store.CreateCopy(ctx, model.Copy{BookID: book.ID, InventoryNo: "NEW", Status: "broken"})), invalid, "status must be one of available, lost, damaged"},
		{"chk_users_role", errorOf(store.UpdateRole(ctx, reader.ID, "Admin")), invalid, "role must be one of reader, librarian, admin"},
		{"chk_loans_due_after_loan", errorOf(store.CreateLoan(ctx, free.ID, reader.ID, yesterday)), invalid, doesNotFit},
		{"long text", errorOf(store.CreateUser(ctx, model.User{Email: strings.Repeat("x", 256), Role: model.RoleReader})), invalid, doesNotFit},
		{"null character", errorOf(store.Books(ctx, repository.BookFilter{Search: "a\x00b", Limit: 1})), invalid, doesNotFit},

		// Every write checks the rules of the model, so no handler can forget them.
		{"empty book", errorOf(store.CreateBook(ctx, model.Book{})), invalid, "title is required"},
		{"change to an empty book", errorOf(store.UpdateBook(ctx, book.ID, model.Book{})), invalid, "title is required"},
		{"empty author", errorOf(store.CreateAuthor(ctx, model.Author{})), invalid, "name is required"},
		{"change to an empty author", store.UpdateAuthor(ctx, ann.ID, model.Author{}), invalid, "name is required"},
		{"empty category", errorOf(store.CreateCategory(ctx, model.Category{})), invalid, "name is required"},
		{"empty copy", errorOf(store.CreateCopy(ctx, model.Copy{BookID: book.ID})), invalid, "inventory number is required"},

		{"fk_copies_book", errorOf(store.CreateCopy(ctx, model.Copy{BookID: unknown, InventoryNo: "NEW"})), missing, "book not found"},
		{"Book", errorOf(store.Book(ctx, unknown)), missing, "book not found"},
		{"UpdateBook", errorOf(store.UpdateBook(ctx, unknown, newBook("New", ref(ann.ID)))), missing, "book not found"},
		{"DeleteBook", store.DeleteBook(ctx, unknown), missing, "book not found"},
		{"Copies", errorOf(store.Copies(ctx, unknown)), missing, "book not found"},
		{"Availability", errorOf(store.Availability(ctx, unknown)), missing, "book not found"},
		{"Author", errorOf(store.Author(ctx, unknown)), missing, "author not found"},
		{"UpdateAuthor", store.UpdateAuthor(ctx, unknown, byName("Ann")), missing, "author not found"},
		{"Category", errorOf(store.Category(ctx, unknown)), missing, "category not found"},
		{"User", errorOf(store.User(ctx, unknown)), missing, "user not found"},
		{"UserByEmail", errorOf(store.UserByEmail(ctx, "nobody@example.com")), missing, "user not found"},
		{"UpdateRole", errorOf(store.UpdateRole(ctx, unknown, model.RoleReader)), missing, "user not found"},
		{"ReturnLoan", errorOf(store.ReturnLoan(ctx, unknown)), missing, "loan not found"},
	}
	// No client can break these two: the transaction that links a book has just written or
	// locked it, and the time of a return is the current time.
	covered := []string{"fk_book_authors_book", "chk_loans_returned_after_loan"}
	for _, tt := range tests {
		covered = append(covered, tt.name)
		if !errors.Is(tt.err, tt.kind) || tt.err.Error() != tt.text {
			t.Errorf("%s: got %q, want %q (%v)", tt.name, tt.err, tt.text, tt.kind)
		}
	}
	if after := countRows(); after != before {
		t.Errorf("the refused calls changed the number of rows from %d to %d", before, after)
	}

	// A UNIQUE constraint has an index of the same name. The query reads only the tables of the
	// catalog: views such as pg_indexes fail when another package drops its schema.
	var rules []string
	err := db.Raw(`SELECT conname FROM pg_constraint WHERE connamespace = current_schema()::regnamespace AND contype IN ('f', 'c')
		UNION SELECT relname FROM pg_index JOIN pg_class ON pg_class.oid = indexrelid
			WHERE relnamespace = current_schema()::regnamespace AND indisunique AND NOT indisprimary`).Scan(&rules).Error
	if err != nil || len(rules) == 0 {
		t.Fatalf("rules of the schema: %v, %v", rules, err)
	}
	for _, rule := range rules {
		if !slices.Contains(covered, rule) {
			t.Errorf("no case for the rule %s: what does the client see?", rule)
		}
	}
}

// overlap runs second while the transaction of first is still open, and returns its error.
// It commits first only when second waits for a lock of first, so the two really meet,
// whatever the speed of the machine.
func overlap(t *testing.T, db *gorm.DB, first, second func(*repository.Store) error) error {
	t.Helper()
	tx := db.Begin()
	defer tx.Rollback() // for a test that fails; after the commit it does nothing
	if err := first(repository.NewStore(tx)); err != nil {
		t.Fatalf("the first change: %v", err)
	}
	var pid int
	tx.Raw("SELECT pg_backend_pid()").Scan(&pid)

	result := make(chan error, 1)
	go func() { result <- second(repository.NewStore(db)) }()
	waits := false
	for end := time.Now().Add(10 * time.Second); !waits; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the second change did not wait for the first one")
		}
		db.Raw("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid)))", pid).Scan(&waits)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatalf("commit the first change: %v", err)
	}
	return <-result
}

func TestChangesAtTheSameMoment(t *testing.T) {
	db := testdb.Schema(t)
	store := repository.NewStore(db)
	ctx := t.Context()
	book := mustBook(t, store, "Shared", byName("Ann"))

	t.Run("two books of one new category", func(t *testing.T) {
		add := func(title, category string) func(*repository.Store) error {
			book := newBook(title, byName(title))
			book.Category.Name = category
			return func(store *repository.Store) error { return errorOf(store.CreateBook(ctx, book)) }
		}
		if err := overlap(t, db, add("First", "Brand New"), add("Second", "brand NEW")); err != nil {
			t.Fatalf("the second book: %v", err)
		}
		books, err := store.Books(ctx, repository.BookFilter{Search: "brand new", Limit: 9})
		if err != nil || len(books) != 2 || books[0].CategoryID != books[1].CategoryID {
			t.Fatalf("books %+v, %v; want two of one category", books, err)
		}
	})
	t.Run("two updates of a book", func(t *testing.T) {
		update := func(title, author string) func(*repository.Store) error {
			return func(store *repository.Store) error {
				return errorOf(store.UpdateBook(ctx, book.ID, newBook(title, byName(author))))
			}
		}
		if err := overlap(t, db, update("Update 1", "Bob"), update("Update 2", "Eve")); err != nil {
			t.Fatalf("the second update: %v", err)
		}
		got, err := store.Book(ctx, book.ID)
		if err != nil || got.Title != "Update 2" || !slices.Equal(namesOf(got.Authors), []string{"Eve"}) {
			t.Fatalf("%q by %v, %v; want only the second update", got.Title, namesOf(got.Authors), err)
		}
	})
	t.Run("two loans of a copy", func(t *testing.T) {
		item := mustCopy(t, store, book.ID, "SHARED", "")
		user := mustUser(t, store, "reader@example.com", model.RoleReader)
		lend := func(store *repository.Store) error {
			return errorOf(store.CreateLoan(ctx, item.ID, user.ID, time.Now().Add(time.Hour)))
		}
		if err := overlap(t, db, lend, lend); !errors.Is(err, repository.ErrConflict) {
			t.Fatalf("the second loan: got %v, want ErrConflict", err)
		}
	})
	t.Run("two admins demote each other", func(t *testing.T) {
		ann := mustUser(t, store, "ann@example.com", model.RoleAdmin)
		bob := mustUser(t, store, "bob@example.com", model.RoleAdmin)
		demote := func(id int) func(*repository.Store) error {
			return func(store *repository.Store) error { return errorOf(store.UpdateRole(ctx, id, model.RoleReader)) }
		}
		if err := overlap(t, db, demote(ann.ID), demote(bob.ID)); !errors.Is(err, repository.ErrConflict) {
			t.Fatalf("the second demotion: got %v, want ErrConflict", err)
		}
		if user, err := store.User(ctx, bob.ID); err != nil || user.Role != model.RoleAdmin {
			t.Fatalf("the last admin is %+v, %v", user, err)
		}
	})
	// An admin resets the password because a stranger knows it. A change by the stranger at the
	// same moment must not undo the reset.
	t.Run("two new passwords of an account", func(t *testing.T) {
		user := mustUser(t, store, "fay@example.com", model.RoleReader)
		set := func(hash string) func(*repository.Store) error {
			return func(store *repository.Store) error { return errorOf(store.SetPassword(ctx, user, hash)) }
		}
		if err := overlap(t, db, set("reset"), set("change")); !errors.Is(err, repository.ErrConflict) {
			t.Fatalf("the second password: got %v, want ErrConflict", err)
		}
		if got, err := store.User(ctx, user.ID); err != nil || got.PasswordHash != "reset" || got.SessionVersion != user.SessionVersion+1 {
			t.Fatalf("the account is %+v, %v; want the first password and one new session version", got, err)
		}
	})
	// Every change locks several accounts. Without one order for all of them, two changes
	// can wait for each other: a deadlock.
	t.Run("many changes of roles", func(t *testing.T) {
		var admins []int
		for _, name := range []string{"carl", "dora", "emil"} {
			admins = append(admins, mustUser(t, store, name+"@example.com", model.RoleAdmin).ID)
		}
		var workers sync.WaitGroup
		for worker := range 15 {
			workers.Go(func() {
				for n := worker; n < worker+10; n++ {
					role := []string{model.RoleReader, model.RoleAdmin}[n%2]
					if _, err := store.UpdateRole(ctx, admins[n%3], role); err != nil && !errors.Is(err, repository.ErrConflict) {
						t.Errorf("user %d to %s: %v", admins[n%3], role, err)
					}
				}
			})
		}
		workers.Wait()
	})
}

// An older server does not know the schema of a newer database, so it must not start there.
func TestRunMigrationsRefusesANewerDatabase(t *testing.T) {
	db := testdb.Schema(t)
	var schema string
	if err := db.Raw("UPDATE schema_migrations SET version = 999 RETURNING current_schema()").Scan(&schema).Error; err != nil {
		t.Fatal(err)
	}
	err := repository.RunMigrations(os.Getenv("TEST_DATABASE_URL") + "&search_path=" + schema)
	if err == nil || !strings.Contains(err.Error(), "999") {
		t.Fatalf("got %v, want an error that names version 999", err)
	}
}
