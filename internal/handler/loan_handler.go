package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
	"libratrack/internal/middleware"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
)

const (
	defaultLoanDays = 14
	maxLoanDays     = 90
)

// CreateLoan handles POST /api/v1/loans: {"copy_id": 1, "user_email": "reader@example.com",
// "due_days": 14}. The email names the reader, because only an admin can list the accounts
// and see their ids.
func (a *API) CreateLoan(c *gin.Context) {
	var req struct {
		CopyID    int    `json:"copy_id"`
		UserEmail string `json:"user_email"`
		DueDays   int    `json:"due_days"`
	}
	req.DueDays = defaultLoanDays
	if !decode(c, &req) {
		return
	}
	if req.CopyID < 1 {
		validationError(c, "copy_id must be a positive integer")
		return
	}
	if req.DueDays < 1 || req.DueDays > maxLoanDays {
		validationError(c, "due_days must be between 1 and 90")
		return
	}
	email, err := auth.NormalizeEmail(req.UserEmail)
	if err != nil {
		validationError(c, "user_email must be a valid email address")
		return
	}

	reader, err := a.Store.UserByEmail(c.Request.Context(), email)
	if errors.Is(err, repository.ErrNotFound) {
		// Not a 404: the route exists, the body refers to an unknown account.
		apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeInvalidReference, "no account has this user_email")
		return
	}
	if err != nil {
		apierror.Fail(c, err)
		return
	}
	dueAt := time.Now().Add(time.Duration(req.DueDays) * 24 * time.Hour)
	loan, err := a.Store.CreateLoan(c.Request.Context(), req.CopyID, reader.ID, dueAt)
	answer(c, http.StatusCreated, loan, err)
}

// ListLoans handles GET /api/v1/loans?active=&inventory_no=&user_email=&page=&limit=.
func (a *API) ListLoans(c *gin.Context) {
	offset, limit, ok := pagination(c)
	if !ok {
		return
	}
	filter, err := loanFilter(c)
	if err != nil {
		apierror.Write(c, http.StatusBadRequest, apierror.CodeValidation, err.Error())
		return
	}
	filter.Offset, filter.Limit = offset, limit
	loans, err := a.Store.Loans(c.Request.Context(), filter)
	answer(c, http.StatusOK, loans, err)
}

// loanFilter reads the filters that are in the query. A blank one is an error: a client
// that lost the inventory number must not get, and then close, the loan of another copy.
func loanFilter(c *gin.Context) (repository.LoanFilter, error) {
	var filter repository.LoanFilter
	if raw, given := c.GetQuery("active"); given {
		active, err := strconv.ParseBool(raw)
		if err != nil {
			return filter, errors.New("active must be true or false")
		}
		filter.Active = &active
	}
	if raw, given := c.GetQuery("inventory_no"); given {
		if err := validate.Required("inventory_no", &raw, validate.MaxInventoryNoLength); err != nil {
			return filter, err
		}
		filter.InventoryNo = raw
	}
	if raw, given := c.GetQuery("user_email"); given {
		email, err := auth.NormalizeEmail(raw)
		if err != nil {
			return filter, errors.New("user_email must be a valid email address")
		}
		filter.UserEmail = email
	}
	return filter, nil
}

// ReturnLoan handles POST /api/v1/loans/{id}/return.
func (a *API) ReturnLoan(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	loan, err := a.Store.ReturnLoan(c.Request.Context(), id)
	answer(c, http.StatusOK, loan, err)
}

// MyLoans handles GET /api/v1/me/loans: the loans of the user from the token.
func (a *API) MyLoans(c *gin.Context) {
	userID := c.GetInt(middleware.ContextUserID)
	loans, err := a.Store.UserLoans(c.Request.Context(), userID)
	answer(c, http.StatusOK, gin.H{"user_id": userID, "loans": loans}, err)
}
