package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"libratrack/internal/model"
)

// LoanFilter selects loans for LoanRepository.List. Empty fields do not filter.
type LoanFilter struct {
	// Active selects the loans that are not returned (true) or the returned ones (false).
	Active *bool
	// InventoryNo and UserEmail must match exactly. Emails are stored in lower case.
	InventoryNo string
	UserEmail   string
	Offset      int
	Limit       int
}

// LoanRepository stores loans of copies to users.
type LoanRepository interface {
	// Create lends a copy. An unknown copy or user gives ErrInvalidReference; a copy
	// that is not in the "available" status or is already on loan gives ErrConflict.
	Create(ctx context.Context, copyID, userID int, dueAt time.Time) (model.Loan, error)
	// Return closes an active loan. An unknown loan gives ErrNotFound and a loan that
	// was already returned gives ErrConflict.
	Return(ctx context.Context, id int) (model.Loan, error)
	// List returns the loans that match filter, ordered by id.
	List(ctx context.Context, filter LoanFilter) ([]model.LoanDetails, error)
	// ListByUser returns the loans of a user ordered by id.
	ListByUser(ctx context.Context, userID int) ([]model.Loan, error)
}

type gormLoanRepository struct {
	db *gorm.DB
}

// NewLoanRepository returns the PostgreSQL implementation of LoanRepository.
func NewLoanRepository(db *gorm.DB) LoanRepository {
	return &gormLoanRepository{db: db}
}

func (r *gormLoanRepository) Create(ctx context.Context, copyID, userID int, dueAt time.Time) (model.Loan, error) {
	var loan model.Loan
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the copy so that its status cannot change while the loan is created.
		var bookCopy model.Copy
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bookCopy, copyID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrInvalidReference
		}
		if err != nil {
			return err
		}
		if bookCopy.Status != model.CopyStatusAvailable {
			return ErrConflict
		}
		// The partial unique index uq_loans_active_copy rejects a second active loan.
		loan = model.Loan{CopyID: copyID, UserID: userID, LoanedAt: time.Now(), DueAt: dueAt}
		return tx.Create(&loan).Error
	})
	if err != nil {
		return model.Loan{}, translate(err)
	}
	return loan, nil
}

func (r *gormLoanRepository) Return(ctx context.Context, id int) (model.Loan, error) {
	db := r.db.WithContext(ctx)
	now := time.Now()
	result := db.Model(&model.Loan{}).Where("id = ? AND returned_at IS NULL", id).
		Updates(map[string]any{"returned_at": now, "updated_at": now})
	if result.Error != nil {
		return model.Loan{}, translate(result.Error)
	}

	var loan model.Loan
	if err := db.First(&loan, id).Error; err != nil {
		return model.Loan{}, translate(err)
	}
	if result.RowsAffected == 0 {
		return model.Loan{}, ErrConflict
	}
	return loan, nil
}

func (r *gormLoanRepository) List(ctx context.Context, filter LoanFilter) ([]model.LoanDetails, error) {
	db := r.db.WithContext(ctx)
	page := db.Model(&model.Loan{}).Order("id")
	if filter.Active != nil {
		if *filter.Active {
			page = page.Where("returned_at IS NULL")
		} else {
			page = page.Where("returned_at IS NOT NULL")
		}
	}
	if filter.InventoryNo != "" {
		page = page.Where("copy_id = (SELECT id FROM copies WHERE inventory_no = ?)", filter.InventoryNo)
	}
	if filter.UserEmail != "" {
		page = page.Where("user_id = (SELECT id FROM users WHERE email = ?)", filter.UserEmail)
	}

	// The page is cut before the joins, so they read the rows of one page only.
	out := make([]model.LoanDetails, 0)
	err := db.Table("(?) AS loans", window(page, filter.Offset, filter.Limit)).
		Select("loans.*, copies.inventory_no, books.title AS book_title, users.email AS user_email").
		Joins("JOIN copies ON copies.id = loans.copy_id").
		Joins("JOIN books ON books.id = copies.book_id").
		Joins("JOIN users ON users.id = loans.user_id").
		Order("loans.id").
		Scan(&out).Error
	if err != nil {
		return nil, translate(err)
	}
	return out, nil
}

func (r *gormLoanRepository) ListByUser(ctx context.Context, userID int) ([]model.Loan, error) {
	out := make([]model.Loan, 0)
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("id").Find(&out).Error; err != nil {
		return nil, translate(err)
	}
	return out, nil
}
