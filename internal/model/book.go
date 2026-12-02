package model

import (
	"strings"
	"time"
)

// Book statuses shown and edited in the web catalog.
const (
	BookStatusAvailable  = "available"
	BookStatusCheckedOut = "checked_out"
	BookStatusArchived   = "archived"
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

// AuthorNames joins the author names with ", ". It is the plain "author" field of the
// course contract and the author column of the web catalog.
func (b Book) AuthorNames() string {
	names := make([]string, 0, len(b.Authors))
	for _, author := range b.Authors {
		if name := strings.TrimSpace(author.FullName); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// IsValidBookStatus reports whether status is one of the Book statuses.
func IsValidBookStatus(status string) bool {
	switch status {
	case BookStatusAvailable, BookStatusCheckedOut, BookStatusArchived:
		return true
	}
	return false
}
