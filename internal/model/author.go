package model

import "time"

// Author is a row of the authors table. Books is filled only when preloaded.
type Author struct {
	ID        int       `json:"id" gorm:"primaryKey"`
	FullName  string    `json:"full_name" gorm:"not null"`
	Bio       *string   `json:"bio"`
	Books     []Book    `json:"-" gorm:"many2many:book_authors"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
