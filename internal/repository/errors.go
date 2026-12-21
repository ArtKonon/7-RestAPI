package repository

import (
	"errors"

	"gorm.io/gorm"
)

// ErrNotFound is returned when the requested row does not exist.
var ErrNotFound = errors.New("record not found")

// ErrConflict is returned when a write breaks a uniqueness or availability rule:
// a duplicate ISBN, category name, email or inventory number, a copy that cannot be
// lent right now, or a book with a copy on loan that cannot be deleted.
var ErrConflict = errors.New("record conflicts with existing data")

// ErrInvalidReference is returned when a write refers to a row that does not exist,
// for example an unknown category or author id.
var ErrInvalidReference = errors.New("referenced record does not exist")

// ErrInvalidValue is returned when PostgreSQL cannot store a value: a text that is too
// long, a number out of range, a character it does not accept or a broken CHECK rule.
// Handlers check their input first (see package validate); this is the safety net.
var ErrInvalidValue = errors.New("value cannot be stored")

// translate maps GORM errors to repository errors. NewDB enables TranslateError, so
// PostgreSQL constraint violations arrive as gorm.ErrDuplicatedKey,
// gorm.ErrForeignKeyViolated and gorm.ErrCheckConstraintViolated.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrConflict
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		return ErrInvalidReference
	case errors.Is(err, gorm.ErrCheckConstraintViolated):
		return ErrInvalidValue
	}
	// GORM has no names for these errors; the driver's error reports its SQLSTATE.
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		switch pgErr.SQLState() {
		case "22001", "22003", "22021": // text too long, number out of range, bad character
			return ErrInvalidValue
		}
	}
	return err
}
