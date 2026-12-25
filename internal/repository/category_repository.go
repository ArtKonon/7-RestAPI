package repository

import (
	"context"

	"libratrack/internal/model"
)

// CreateCategory stores a category. The same name in another case gives ErrConflict.
func (s *Store) CreateCategory(ctx context.Context, category model.Category) (model.Category, error) {
	if err := category.Normalize(); err != nil {
		return model.Category{}, invalid(err)
	}
	err := s.db.WithContext(ctx).Create(&category).Error
	return category, translate(err)
}

// Category returns one category.
func (s *Store) Category(ctx context.Context, id int) (model.Category, error) {
	return one[model.Category](s.db.WithContext(ctx).Where("id = ?", id), notFound("category"))
}

// Categories returns every category, ordered by id.
func (s *Store) Categories(ctx context.Context) ([]model.Category, error) {
	return all[model.Category](s.db.WithContext(ctx).Order("id"))
}
