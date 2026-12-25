package model

import (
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
	ID          int       `json:"id" gorm:"primaryKey"`
	BookID      int       `json:"book_id" gorm:"not null"`
	InventoryNo string    `json:"inventory_no" gorm:"not null"`
	Status      string    `json:"status" gorm:"not null;default:available"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Normalize trims the texts and returns an error when the inventory number breaks a
// rule. A blank status becomes the default of the column.
func (c *Copy) Normalize() error {
	c.Status = strings.TrimSpace(c.Status)
	return validate.Required("inventory number", &c.InventoryNo, validate.MaxInventoryNoLength)
}

// Availability counts the copies of one book. Copies that are on loan, lost or damaged
// are not available.
type Availability struct {
	BookID          int   `json:"book_id"`
	TotalCopies     int64 `json:"total_copies"`
	AvailableCopies int64 `json:"available_copies"`
}
