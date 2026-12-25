package model

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"libratrack/internal/validate"
)

// Book statuses allowed by the chk_books_status constraint.
const (
	BookStatusAvailable  = "available"
	BookStatusCheckedOut = "checked_out"
	BookStatusArchived   = "archived"
)

const (
	maxPrice   = 99999999.99 // the largest value of the NUMERIC(10, 2) column
	maxAuthors = 100         // one request must not write thousands of rows
)

// Book is the catalog entity stored in the books table. The JSON shape of a book is
// defined by the handler DTOs, not by this struct.
type Book struct {
	ID            int      `gorm:"primaryKey"`
	Title         string   `gorm:"not null"`
	ISBN          string   `gorm:"column:isbn;not null"`
	CategoryID    int      `gorm:"not null"`
	Category      Category `gorm:"foreignKey:CategoryID"`
	Authors       []Author `gorm:"many2many:book_authors"`
	PublishedYear *int
	Description   *string
	Status        string `gorm:"not null;default:available"`
	Price         *float64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Normalize trims the texts, sets the default status and returns the first broken rule.
// The category and every author need an id or a name; with an id the name is not used.
func (b *Book) Normalize() error {
	if b.Status == "" {
		b.Status = BookStatusAvailable
	}
	if err := validate.Required("title", &b.Title, validate.MaxNameLength); err != nil {
		return err
	}
	if err := validate.Required("ISBN", &b.ISBN, validate.MaxISBNLength); err != nil {
		return err
	}
	if b.CategoryID == 0 {
		if err := validate.Required("category", &b.Category.Name, validate.MaxNameLength); err != nil {
			return err
		}
	}
	if len(b.Authors) == 0 {
		return errors.New("author is required")
	}
	if len(b.Authors) > maxAuthors {
		return errors.New("a book can have at most 100 authors")
	}
	for i := range b.Authors {
		if b.Authors[i].ID == 0 {
			if err := validate.Required("author", &b.Authors[i].FullName, validate.MaxNameLength); err != nil {
				return err
			}
		}
	}
	if b.Price != nil && !(*b.Price >= 0 && *b.Price <= maxPrice) { // NaN is not in the range
		return errors.New("price must be a number from 0 to 99999999.99")
	}
	// The column takes more, but a year outside this range is a typing error.
	if b.PublishedYear != nil && (*b.PublishedYear < 1 || *b.PublishedYear > 9999) {
		return errors.New("published year must be from 1 to 9999")
	}
	if b.Description != nil {
		return validate.Text("description", *b.Description, 0)
	}
	return nil
}

// AuthorNames joins the author names with ", " for the author column of the web catalog.
func (b Book) AuthorNames() string {
	names := make([]string, 0, len(b.Authors))
	for _, author := range b.Authors {
		if name := strings.TrimSpace(author.FullName); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// PriceText returns the price as "39.50", or "" when there is none.
func (b Book) PriceText() string {
	if b.Price == nil {
		return ""
	}
	return strconv.FormatFloat(*b.Price, 'f', 2, 64)
}
