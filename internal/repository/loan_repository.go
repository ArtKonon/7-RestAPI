package repository

import (
	"context"
	"time"

	"libratrack/internal/model"
)

// LoanFilter selects a page of loans. Empty fields do not filter.
type LoanFilter struct {
	// Active selects the loans that are not returned (true) or the returned ones (false).
	Active *bool
	// InventoryNo and UserEmail must match exactly. Emails are stored in lower case.
	InventoryNo string
	UserEmail   string
	Offset      int
	Limit       int
}

// CreateLoan lends a copy to a user. A copy that is lost, damaged or on loan gives
// ErrConflict.
func (s *Store) CreateLoan(ctx context.Context, copyID, userID int, dueAt time.Time) (model.Loan, error) {
	db := s.db.WithContext(ctx)
	item, err := one[model.Copy](db.Where("id = ?", copyID), rules["fk_loans_copy"])
	if err != nil {
		return model.Loan{}, err
	}
	if item.Status != model.CopyStatusAvailable {
		return model.Loan{}, errCopyUnavailable
	}
	// The index uq_loans_active_copy refuses a second active loan, also of two requests at
	// the same moment.
	loan := model.Loan{CopyID: copyID, UserID: userID, LoanedAt: time.Now(), DueAt: dueAt}
	err = db.Create(&loan).Error
	return loan, translate(err)
}

// ReturnLoan closes an active loan. A loan that is returned already gives ErrConflict.
func (s *Store) ReturnLoan(ctx context.Context, id int) (model.Loan, error) {
	db := s.db.WithContext(ctx)
	closed := db.Model(&model.Loan{}).Where("id = ? AND returned_at IS NULL", id).Update("returned_at", time.Now())
	if closed.Error != nil {
		return model.Loan{}, translate(closed.Error)
	}
	loan, err := one[model.Loan](db.Where("id = ?", id), notFound("loan"))
	if err == nil && closed.RowsAffected == 0 {
		err = clientError{ErrConflict, "loan was already returned"}
	}
	return loan, err
}

// Loans returns a page of loans with the copy, the book and the reader, ordered by id.
func (s *Store) Loans(ctx context.Context, filter LoanFilter) ([]model.LoanDetails, error) {
	query := s.db.WithContext(ctx).Model(&model.Loan{}).
		Select("loans.*, copies.inventory_no, books.title AS book_title, users.email AS user_email").
		Joins("JOIN copies ON copies.id = loans.copy_id").
		Joins("JOIN books ON books.id = copies.book_id").
		Joins("JOIN users ON users.id = loans.user_id").
		Order("loans.id").Offset(filter.Offset).Limit(filter.Limit)
	if filter.Active != nil {
		if *filter.Active {
			query = query.Where("loans.returned_at IS NULL")
		} else {
			query = query.Where("loans.returned_at IS NOT NULL")
		}
	}
	if filter.InventoryNo != "" {
		query = query.Where("copies.inventory_no = ?", filter.InventoryNo)
	}
	if filter.UserEmail != "" {
		query = query.Where("users.email = ?", filter.UserEmail)
	}
	return all[model.LoanDetails](query)
}

// UserLoans returns the loans of one user, ordered by id.
func (s *Store) UserLoans(ctx context.Context, userID int) ([]model.Loan, error) {
	return all[model.Loan](s.db.WithContext(ctx).Where("user_id = ?", userID).Order("id"))
}
