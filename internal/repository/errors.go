package repository

import (
	"errors"

	"gorm.io/gorm"
)

// ErrNotFound is returned when the requested row does not exist.
var ErrNotFound = errors.New("record not found")

// ErrConflict is returned when a write breaks a uniqueness or availability rule:
// a duplicate ISBN, category name, email or inventory number, or a copy that cannot
// be lent right now.
var ErrConflict = errors.New("record conflicts with existing data")

// ErrInvalidReference is returned when a write refers to a row that does not exist,
// for example an unknown category or author id.
var ErrInvalidReference = errors.New("referenced record does not exist")

// translate maps GORM errors to repository errors. NewDB enables TranslateError, so
// PostgreSQL constraint violations arrive as gorm.ErrDuplicatedKey and
// gorm.ErrForeignKeyViolated.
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
	}
	return err
}
