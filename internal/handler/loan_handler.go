package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/middleware"
	"libratrack/internal/repository"
)

const (
	defaultLoanDays = 14
	maxLoanDays     = 90
)

// LoanHandler serves /api/v1/loans (staff) and /api/v1/me/loans (any signed-in user).
type LoanHandler struct {
	loans repository.LoanRepository
}

// NewLoanHandler returns a handler backed by loans.
func NewLoanHandler(loans repository.LoanRepository) *LoanHandler {
	return &LoanHandler{loans: loans}
}

var loanMessages = errorMessages{
	NotFound:         "loan not found",
	InvalidReference: "copy or user does not exist",
}

// Create handles POST /api/v1/loans: {"copy_id": 1, "user_id": 2, "due_days": 14}.
func (h *LoanHandler) Create(c *gin.Context) {
	var req struct {
		CopyID  *int `json:"copy_id"`
		UserID  *int `json:"user_id"`
		DueDays *int `json:"due_days"`
	}
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	if req.CopyID == nil || *req.CopyID <= 0 || req.UserID == nil || *req.UserID <= 0 {
		validationError(c, "copy_id and user_id must be positive integers")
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
