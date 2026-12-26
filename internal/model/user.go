package model

import "time"

// Roles allowed by the chk_users_role constraint.
const (
	RoleReader    = "reader"
	RoleLibrarian = "librarian"
	RoleAdmin     = "admin"
)

// User is an account. PasswordHash and SessionVersion are never serialized. A new session
// version ends every sign-in of the account, because each token holds the version of its time.
type User struct {
	ID             int       `json:"id"`
	Email          string    `json:"email"`
	PasswordHash   string    `json:"-"`
	SessionVersion int       `json:"-"`
	Role           string    `json:"role"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
