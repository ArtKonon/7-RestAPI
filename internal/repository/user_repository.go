package repository

import (
	"context"
	"slices"

	"gorm.io/gorm"

	"libratrack/internal/model"
)

// CreateUser stores an account. The email must be in lower case; a used one gives
// ErrEmailTaken.
func (s *Store) CreateUser(ctx context.Context, user model.User) (model.User, error) {
	err := s.db.WithContext(ctx).Create(&user).Error
	return user, translate(err)
}

// User returns one account.
func (s *Store) User(ctx context.Context, id int) (model.User, error) {
	return one[model.User](s.db.WithContext(ctx).Where("id = ?", id), notFound("user"))
}

// UserByEmail returns the account with this email in lower case.
func (s *Store) UserByEmail(ctx context.Context, email string) (model.User, error) {
	return one[model.User](s.db.WithContext(ctx).Where("email = ?", email), notFound("user"))
}

// Users returns every account, ordered by id.
func (s *Store) Users(ctx context.Context) ([]model.User, error) {
	return all[model.User](s.db.WithContext(ctx).Order("id"))
}

// UpdateRole changes the role of an account. The last admin keeps the role (ErrConflict):
// without an admin nobody could manage the roles.
func (s *Store) UpdateRole(ctx context.Context, id int, role string) (model.User, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock this account and every admin. Of two admins who demote each other at the same
		// moment, the second one waits here and then finds no other admin. Every change locks
		// in the order of the ids, so two changes never wait for each other.
		var locked []int
		err := tx.Model(&model.User{}).Clauses(forUpdate).
			Where("id = ? OR role = ?", id, model.RoleAdmin).Order("id").Pluck("id", &locked).Error
		if err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", id).Update("role", role).Error; err != nil {
			return err
		}
		if role != model.RoleAdmin && slices.Equal(locked, []int{id}) {
			return clientError{ErrConflict, "this is the last administrator, make another account admin first"}
		}
		return nil
	})
	if err != nil {
		return model.User{}, translate(err)
	}
	return s.User(ctx, id)
}
