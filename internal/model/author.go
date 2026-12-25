package model

import (
	"strings"
	"time"

	"libratrack/internal/validate"
)

// Author is a row of the authors table. Names are not unique: two authors may share one.
// Books is filled only by the author list of the web catalog.
type Author struct {
	ID        int       `json:"id" gorm:"primaryKey"`
	FullName  string    `json:"full_name" gorm:"not null"`
	Bio       *string   `json:"bio"`
	Books     []Book    `json:"-" gorm:"many2many:book_authors"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Normalize trims the name and the bio and returns the first broken rule. A blank bio
// becomes nil.
func (a *Author) Normalize() error {
	if err := validate.Required("name", &a.FullName, validate.MaxNameLength); err != nil {
		return err
	}
	if a.Bio == nil {
		return nil
	}
	bio := strings.TrimSpace(*a.Bio)
	if bio == "" {
		a.Bio = nil
		return nil
	}
	a.Bio = &bio
	return validate.Text("bio", bio, 0)
}

// BioText returns the bio, or "" when there is none.
func (a Author) BioText() string {
	if a.Bio == nil {
		return ""
	}
	return *a.Bio
}
