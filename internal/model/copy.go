package model

import (
	"cmp"
	"strings"
	"time"

	"libratrack/internal/validate"
)

// Copy statuses allowed by the chk_copies_status constraint.
const (
	CopyStatusAvailable = "available"
	CopyStatusLost      = "lost"
	CopyStatusDamaged   = "damaged"
)

// Copy is a physical copy of a book.
type Copy struct {
	ID          int       `json:"id"`
	BookID      int       `json:"book_id"`
	InventoryNo string    `json:"inventory_no"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Normalize trims the texts, sets the default status and returns an error when the
// inventory number breaks a rule.
func (c *Copy) Normalize() error {
	c.Status = cmp.Or(strings.TrimSpace(c.Status), CopyStatusAvailable)
	return validate.Required("inventory number", &c.InventoryNo, validate.MaxInventoryNoLength)
}

// Availability counts the copies of one book. Copies that are on loan, lost or damaged
// are not available.
type Availability struct {
	BookID          int   `json:"book_id"`
	TotalCopies     int64 `json:"total_copies"`
	AvailableCopies int64 `json:"available_copies"`
}
