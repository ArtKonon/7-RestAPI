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
	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
)

const (
	defaultLoanDays = 14
	maxLoanDays     = 90
)

// LoanHandler serves /api/v1/loans (staff) and /api/v1/me/loans (any signed-in user).
type LoanHandler struct {
	loans repository.LoanRepository
	users auth.UserFinder
}

// NewLoanHandler returns a handler backed by loans. It finds readers by email in users.
func NewLoanHandler(loans repository.LoanRepository, users auth.UserFinder) *LoanHandler {
	return &LoanHandler{loans: loans, users: users}
}

var loanMessages = errorMessages{
	NotFound:         "loan not found",
	InvalidReference: "copy or user does not exist",
}

// Create handles POST /api/v1/loans: {"copy_id": 1, "user_email": "reader@example.com",
// "due_days": 14}. A client that knows the id of the account can send user_id instead of
// user_email; a librarian does not, because only an admin can list the accounts.
func (h *LoanHandler) Create(c *gin.Context) {
	var req struct {
		CopyID    *int    `json:"copy_id"`
		UserID    *int    `json:"user_id"`
		UserEmail *string `json:"user_email"`
		DueDays   *int    `json:"due_days"`
	}
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	if req.CopyID == nil || *req.CopyID <= 0 {
		validationError(c, "copy_id must be a positive integer")
		return
	}
	if (req.UserID == nil) == (req.UserEmail == nil) {
		validationError(c, "exactly one of user_email and user_id is required")
		return
	}
	if req.UserID != nil && *req.UserID <= 0 {
		validationError(c, "user_id must be a positive integer")
		return
	}
	days := defaultLoanDays
	if req.DueDays != nil {
		days = *req.DueDays
	}
	if days < 1 || days > maxLoanDays {
		validationError(c, "due_days must be between 1 and 90")
		return
	}

	if req.UserEmail != nil {
		email, err := auth.NormalizeEmail(*req.UserEmail)
		if err != nil {
			validationError(c, "user_email must be a valid email address")
			return
		}
		user, err := h.users.GetByEmail(c.Request.Context(), email)
		if errors.Is(err, repository.ErrNotFound) {
			err = repository.ErrInvalidReference // the same answer as for an unknown user_id
		}
		if err != nil {
			writeRepoError(c, err, errorMessages{InvalidReference: "no account has this user_email"})
			return
		}
		req.UserID = &user.ID
	}

	dueAt := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	loan, err := h.loans.Create(c.Request.Context(), *req.CopyID, *req.UserID, dueAt)
	if err != nil {
		writeRepoError(c, err, errorMessages{
			InvalidReference: loanMessages.InvalidReference,
			Conflict:         "copy is not available for loan",
		})
		return
	}
	c.JSON(http.StatusCreated, loan)
}

// List handles GET /api/v1/loans?active=&inventory_no=&user_email=&page=&limit=.
func (h *LoanHandler) List(c *gin.Context) {
	window, ok := parsePagination(c)
	if !ok {
		invalidPaginationError(c)
		return
	}
	filter, err := loanFilter(c)
	if err != nil {
		apierror.Write(c, http.StatusBadRequest, apierror.CodeValidation, err.Error())
		return
	}
	if window.Empty {
		c.JSON(http.StatusOK, []model.LoanDetails{})
		return
	}
	filter.Offset, filter.Limit = window.Offset, window.Limit
	loans, err := h.loans.List(c.Request.Context(), filter)
	if err != nil {
		writeRepoError(c, err, loanMessages)
		return
	}
	c.JSON(http.StatusOK, loans)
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
		number, err := requiredText("inventory_no", &raw, validate.MaxInventoryNoLength)
		if err != nil {
			return filter, err
		}
		filter.InventoryNo = number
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

// Return handles POST /api/v1/loans/{id}/return.
func (h *LoanHandler) Return(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	loan, err := h.loans.Return(c.Request.Context(), id)
	if err != nil {
		writeRepoError(c, err, errorMessages{NotFound: loanMessages.NotFound, Conflict: "loan was already returned"})
		return
	}
	c.JSON(http.StatusOK, loan)
}

// Mine handles GET /api/v1/me/loans: the loans of the user from the token.
func (h *LoanHandler) Mine(c *gin.Context) {
	userID := c.GetInt(middleware.ContextUserID)
	if userID <= 0 {
		apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "unauthorized")
		return
	}
	loans, err := h.loans.ListByUser(c.Request.Context(), userID)
	if err != nil {
		writeRepoError(c, err, loanMessages)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user_id": userID, "loans": loans})
}
