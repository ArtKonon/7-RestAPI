package model

import "time"

// Roles allowed by the chk_users_role constraint.
const (
	RoleReader    = "reader"
	RoleLibrarian = "librarian"
	RoleAdmin     = "admin"
)

// User is an account. PasswordHash is never serialized.
type User struct {
	ID           int       `json:"id" gorm:"primaryKey"`
	Email        string    `json:"email" gorm:"not null"`
	PasswordHash string    `json:"-" gorm:"column:password_hash;not null"`
	Role         string    `json:"role" gorm:"not null;default:reader"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// IsValidRole reports whether role is one of the user roles.
func IsValidRole(role string) bool {
	switch role {
	case RoleReader, RoleLibrarian, RoleAdmin:
		return true
	}
	return false
}

// RegisterRequest is the only shape accepted by POST /auth/register, so a client
// cannot set its own role or password hash (mass assignment).
type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginRequest is the body of POST /auth/login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}
