package repository

import (
	"context"

	"gorm.io/gorm"

	"libratrack/internal/model"
)

// CategoryRepository stores categories. Names are unique ignoring case.
type CategoryRepository interface {
	// Create inserts category and fills its id; a duplicate name gives ErrConflict.
	Create(ctx context.Context, category *model.Category) error
	List(ctx context.Context) ([]model.Category, error)
	GetByID(ctx context.Context, id int) (model.Category, error)
}

type gormCategoryRepository struct {
	db *gorm.DB
}

// NewCategoryRepository returns the PostgreSQL implementation of CategoryRepository.
func NewCategoryRepository(db *gorm.DB) CategoryRepository {
	return &gormCategoryRepository{db: db}
}

func (r *gormCategoryRepository) Create(ctx context.Context, category *model.Category) error {
	return translate(r.db.WithContext(ctx).Create(category).Error)
}

func (r *gormCategoryRepository) List(ctx context.Context) ([]model.Category, error) {
	out := make([]model.Category, 0)
	if err := r.db.WithContext(ctx).Order("id").Find(&out).Error; err != nil {
		return nil, translate(err)
	}
	return out, nil
}

func (r *gormCategoryRepository) GetByID(ctx context.Context, id int) (model.Category, error) {
	var category model.Category
	if err := r.db.WithContext(ctx).First(&category, id).Error; err != nil {
		return model.Category{}, translate(err)
	}
	return category, nil
}
