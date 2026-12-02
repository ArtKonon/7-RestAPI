package repository

import (
	"context"

	"gorm.io/gorm"

	"libratrack/internal/model"
)

// UserRepository stores accounts. Emails are stored in lower case.
type UserRepository interface {
	// Create inserts user and fills its id; a taken email gives ErrConflict.
	Create(ctx context.Context, user *model.User) error
	GetByEmail(ctx context.Context, email string) (model.User, error)
	GetByID(ctx context.Context, id int) (model.User, error)
	List(ctx context.Context) ([]model.User, error)
	// UpdateRole changes the role of a user and returns the updated user.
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
	result := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Update("role", role)
	if result.Error != nil {
		return model.User{}, translate(result.Error)
	}
	if result.RowsAffected == 0 {
		return model.User{}, ErrNotFound
	}
	return r.GetByID(ctx, id)
}
