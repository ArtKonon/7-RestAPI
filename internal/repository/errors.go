package repository

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// The kinds of errors that a client can cause. errors.Is finds the kind; Error() is a
// text that the client can read. Every other error is a failure of the server.

// ErrNotFound means that the record of the request does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict means that the request does not fit the stored data: a duplicate, or a
// copy or an account in the wrong state.
var ErrConflict = errors.New("conflict")

// ErrInvalidReference means that a record names another one that does not exist.
var ErrInvalidReference = errors.New("invalid reference")

// ErrInvalidValue means that a value breaks a rule of its field.
var ErrInvalidValue = errors.New("invalid value")

// ErrEmailTaken is the ErrConflict of a registration: another account has the email.
var ErrEmailTaken error = clientError{ErrConflict, "an account with this email already exists"}

// clientError is an error of one of these kinds with the text for the client.
type clientError struct {
	kind error
	text string
}

func (e clientError) Error() string { return e.text }
func (e clientError) Unwrap() error { return e.kind }

func notFound(record string) error {
	return clientError{ErrNotFound, record + " not found"}
}

// invalid makes an error of the model an error for the client.
func invalid(err error) error {
	return clientError{ErrInvalidValue, err.Error()}
}

var errCopyUnavailable = clientError{ErrConflict, "copy is not available for loan"}

// rules holds the answer for every rule of the database that a client can break, by the
// name of the constraint, index or trigger. PostgreSQL checks them, so they also hold for
// requests that come at the same moment.
var rules = map[string]error{
	"books_isbn_key":           clientError{ErrConflict, "a book with this ISBN already exists"},
	"categories_name_key":      clientError{ErrConflict, "a category with this name already exists"},
	"uq_categories_name_lower": clientError{ErrConflict, "a category with this name already exists"},
	"copies_inventory_no_key":  clientError{ErrConflict, "a copy with this inventory number already exists"},
	"users_email_key":          ErrEmailTaken,
	"uq_loans_active_copy":     errCopyUnavailable,
	"trg_loans_keep_active":    clientError{ErrConflict, "a copy of this book is on loan. Take it back before you delete the book"},

	"fk_books_category":      clientError{ErrInvalidReference, "category does not exist"},
	"fk_book_authors_author": clientError{ErrInvalidReference, "author does not exist"},
	"fk_loans_copy":          clientError{ErrInvalidReference, "copy does not exist"},
	"fk_loans_user":          clientError{ErrInvalidReference, "user does not exist"},
	"fk_copies_book":         notFound("book"), // the book is in the address of the request

	"chk_books_status":  clientError{ErrInvalidValue, "status must be one of available, checked_out, archived"},
	"chk_copies_status": clientError{ErrInvalidValue, "status must be one of available, lost, damaged"},
	"chk_users_role":    clientError{ErrInvalidValue, "role must be one of reader, librarian, admin"},
}

// translate finds the client error behind an error of PostgreSQL.
func translate(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	name := pgErr.ConstraintName
	if name == "" && pgErr.Code == "23503" {
		name = "trg_loans_keep_active" // its error has the code of a foreign key, but no name
	}
	if rule, ok := rules[name]; ok {
		return rule
	}
	switch pgErr.Code {
	case "22001", "22003", "22021", "23514": // too long, out of range, bad character, CHECK
		return clientError{ErrInvalidValue, "a value is too long, out of range or has characters that cannot be stored"}
	}
	return err
}
