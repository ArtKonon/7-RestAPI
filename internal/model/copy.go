package model

import "time"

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

// IsValidCopyStatus reports whether status is one of the Copy statuses.
func IsValidCopyStatus(status string) bool {
	switch status {
	case CopyStatusAvailable, CopyStatusLost, CopyStatusDamaged:
		return true
	}
	return false
}
