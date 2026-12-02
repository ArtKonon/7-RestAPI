package model

import "time"

// Loan records that a copy was lent to a user. A loan is active while ReturnedAt is nil;
// the database allows at most one active loan per copy.
type Loan struct {
	ID         int        `json:"id" gorm:"primaryKey"`
	CopyID     int        `json:"copy_id" gorm:"not null"`
	UserID     int        `json:"user_id" gorm:"not null"`
	LoanedAt   time.Time  `json:"loaned_at"`
	DueAt      time.Time  `json:"due_at"`
	ReturnedAt *time.Time `json:"returned_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
