// Package validate checks texts against the limits of the database columns, so a value
// that PostgreSQL cannot store is a clear input error instead of a 500.
package validate

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits of the columns in migrations/. Lengths are in characters, as in VARCHAR(n).
const (
	MaxNameLength        = 255 // book titles, author and category names, emails
	MaxISBNLength        = 64
	MaxInventoryNoLength = 100
)

// Text returns an error when value is longer than maxLength characters or has
// characters that PostgreSQL rejects. maxLength 0 means no limit. The error text starts
// with name, the word for the value that the client knows.
func Text(name, value string, maxLength int) error {
	switch {
	case !utf8.ValidString(value):
		return fmt.Errorf("%s must be valid UTF-8 text", name)
	case strings.ContainsRune(value, 0):
		return fmt.Errorf("%s must not contain a null character", name)
	case maxLength > 0 && utf8.RuneCountInString(value) > maxLength:
		return fmt.Errorf("%s must be at most %d characters long", name, maxLength)
	}
	return nil
}

// Required trims value and checks it as Text does. A blank value is an error too.
func Required(name string, value *string, maxLength int) error {
	*value = strings.TrimSpace(*value)
	if *value == "" {
		return fmt.Errorf("%s is required", name)
	}
	return Text(name, *value, maxLength)
}
