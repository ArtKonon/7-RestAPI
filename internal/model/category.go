package model

import (
	"time"

	"libratrack/internal/validate"
)

// Category is a row of the categories table. Names are unique ignoring case.
type Category struct {
	ID        int       `json:"id" gorm:"primaryKey"`
	Name      string    `json:"name" gorm:"not null"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Normalize trims the name and returns an error when it breaks a rule.
func (c *Category) Normalize() error {
	return validate.Required("name", &c.Name, validate.MaxNameLength)
}
