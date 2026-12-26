package repository

import (
	"context"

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

// SetPassword stores the hash of a new password and ends every sign-in of the account. user is
// the account as the caller has read it. If its session version has changed since then, the
// call stores nothing (ErrConflict): it must not undo a reset that came in between.
func (s *Store) SetPassword(ctx context.Context, user model.User, hash string) (model.User, error) {
	return one[model.User](s.db.WithContext(ctx).Raw(`UPDATE users
		SET password_hash = ?, session_version = session_version + 1
		WHERE id = ? AND session_version = ? RETURNING *`, hash, user.ID, user.SessionVersion),
		clientError{ErrConflict, "the account has changed at the same moment. Try again"})
}

// EndSessions ends every sign-in of an account that still has this session version.
func (s *Store) EndSessions(ctx context.Context, id, version int) error {
	return s.db.WithContext(ctx).Exec(`UPDATE users SET session_version = session_version + 1
		WHERE id = ? AND session_version = ?`, id, version).Error
}

// UpdateRole changes the role of an account. The last admin keeps the role (ErrConflict):
// without an admin nobody could manage the roles.
func (s *Store) UpdateRole(ctx context.Context, id int, role string) (model.User, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock this account and every admin. Of two admins who demote each other at the same
		// moment, the second one waits here and then finds no other admin. Every change locks
		// in the order of the ids, so two changes never wait for each other.
		var locked []model.User
		err := tx.Clauses(forUpdate).Where("id = ? OR role = ?", id, model.RoleAdmin).Order("id").Find(&locked).Error
		if err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", id).Update("role", role).Error; err != nil {
			return err
		}
		lastAdmin := len(locked) == 1 && locked[0].ID == id && locked[0].Role == model.RoleAdmin
		if lastAdmin && role != model.RoleAdmin {
			return clientError{ErrConflict, "this is the last administrator, make another account admin first"}
		}
		return nil
	})
	if err != nil {
		return model.User{}, translate(err)
	}
	return s.User(ctx, id)
}
