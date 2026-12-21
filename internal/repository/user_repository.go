package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"libratrack/internal/model"
)

// UserRepository stores accounts. Emails are stored in lower case.
type UserRepository interface {
	// Create inserts user and fills its id; a taken email gives ErrConflict.
	Create(ctx context.Context, user *model.User) error
	GetByEmail(ctx context.Context, email string) (model.User, error)
	GetByID(ctx context.Context, id int) (model.User, error)
	List(ctx context.Context) ([]model.User, error)
	// UpdateRole changes the role of a user and returns the updated user. Taking the
	// role from the last admin gives ErrConflict.
	UpdateRole(ctx context.Context, id int, role string) (model.User, error)
}

type gormUserRepository struct {
	db *gorm.DB
}

// NewUserRepository returns the PostgreSQL implementation of UserRepository.
func NewUserRepository(db *gorm.DB) UserRepository {
	return &gormUserRepository{db: db}
}

func (r *gormUserRepository) Create(ctx context.Context, user *model.User) error {
	return translate(r.db.WithContext(ctx).Create(user).Error)
}

func (r *gormUserRepository) GetByEmail(ctx context.Context, email string) (model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("email = ?", email).First(&user).Error; err != nil {
		return model.User{}, translate(err)
	}
	return user, nil
}

func (r *gormUserRepository) GetByID(ctx context.Context, id int) (model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).First(&user, id).Error; err != nil {
		return model.User{}, translate(err)
	}
	return user, nil
}

func (r *gormUserRepository) List(ctx context.Context) ([]model.User, error) {
	out := make([]model.User, 0)
	if err := r.db.WithContext(ctx).Order("id").Find(&out).Error; err != nil {
		return nil, translate(err)
	}
	return out, nil
}

func (r *gormUserRepository) UpdateRole(ctx context.Context, id int, role string) (model.User, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if role != model.RoleAdmin {
			if err := keepAnotherAdmin(tx, id); err != nil {
				return err
			}
		}
		result := tx.Model(&model.User{}).Where("id = ?", id).Update("role", role)
		if result.Error == nil && result.RowsAffected == 0 {
			return ErrNotFound
		}
		return result.Error
	})
	if err != nil {
		return model.User{}, translate(err)
	}
	return r.GetByID(ctx, id)
}

// keepAnotherAdmin returns ErrConflict when user id is the only admin. It locks the
// admin rows until the transaction ends. So of two admins who demote each other at the
// same moment, the second one waits and then sees the change of the first. The order
// by id prevents a deadlock.
func keepAnotherAdmin(tx *gorm.DB, id int) error {
	var admins []int
	err := tx.Model(&model.User{}).Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("role = ?", model.RoleAdmin).Order("id").Pluck("id", &admins).Error
	if err != nil {
		return err
	}
	if len(admins) == 1 && admins[0] == id {
		return ErrConflict
	}
	return nil
}
