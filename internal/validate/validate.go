// Package validate checks user input against the limits of the database columns, so a
// value that PostgreSQL cannot store is a clear input error instead of a 500.
package validate

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits of the columns in migrations/. Lengths are in characters, as in VARCHAR(n).
const (
	MaxNameLength        = 255 // book titles, author and category names, emails
	MaxISBNLength        = 64
	MaxInventoryNoLength = 100
	// MaxPrice is the largest value of the NUMERIC(10, 2) price column.
	MaxPrice = 99999999.99
)

// Publication years the catalog accepts. The INTEGER column would take more, but a year
// outside this range is a typing error.
const (
	MinYear = 1
	MaxYear = 9999
)

// Text returns an error when value is longer than maxLength characters or has
// characters PostgreSQL rejects. maxLength 0 means no limit. The error text continues a
// field name: "title " + err.Error().
func Text(value string, maxLength int) error {
	switch {
	case !utf8.ValidString(value):
		return errors.New("must be valid UTF-8 text")
	case strings.ContainsRune(value, 0):
		return errors.New("must not contain a null character")
	case maxLength > 0 && utf8.RuneCountInString(value) > maxLength:
		return fmt.Errorf("must be at most %d characters long", maxLength)
	}
	return nil
}

// Year returns an error when year is outside MinYear and MaxYear.
func Year(year int) error {
	if year < MinYear || year > MaxYear {
		return fmt.Errorf("must be between %d and %d", MinYear, MaxYear)
	}
	return nil
}
