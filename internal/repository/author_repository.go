package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"libratrack/internal/model"
)

// AuthorRepository stores authors.
type AuthorRepository interface {
	// Create inserts author and fills its id.
	Create(ctx context.Context, author *model.Author) error
	List(ctx context.Context) ([]model.Author, error)
	GetByID(ctx context.Context, id int) (model.Author, error)
}

type gormAuthorRepository struct {
	db *gorm.DB
}

// NewAuthorRepository returns the PostgreSQL implementation of AuthorRepository.
func NewAuthorRepository(db *gorm.DB) AuthorRepository {
	return &gormAuthorRepository{db: db}
}

func (r *gormAuthorRepository) Create(ctx context.Context, author *model.Author) error {
	author.Bio = normalizeBio(author.Bio)
	return translate(r.db.WithContext(ctx).Omit(clause.Associations).Create(author).Error)
}

func (r *gormAuthorRepository) List(ctx context.Context) ([]model.Author, error) {
	out := make([]model.Author, 0)
	if err := r.db.WithContext(ctx).Order("id").Find(&out).Error; err != nil {
		return nil, translate(err)
	}
	return out, nil
}

func (r *gormAuthorRepository) GetByID(ctx context.Context, id int) (model.Author, error) {
	var author model.Author
	if err := r.db.WithContext(ctx).First(&author, id).Error; err != nil {
		return model.Author{}, translate(err)
	}
	return author, nil
}
