package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

const tokenTTL = 24 * time.Hour

// AuthHandler serves registration and login.
type AuthHandler struct {
	users repository.UserRepository
}

// NewAuthHandler returns a handler backed by users.
func NewAuthHandler(users repository.UserRepository) *AuthHandler {
	return &AuthHandler{users: users}
}

type userResponse struct {
	ID    int    `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

func newUserResponse(user model.User) userResponse {
	return userResponse{ID: user.ID, Email: user.Email, Role: user.Role}
}

// Register handles POST /api/v1/auth/register. Only email and password are read from
// the body (model.RegisterRequest); every new account is a reader.
func (h *AuthHandler) Register(c *gin.Context) {
	var req model.RegisterRequest
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	email, err := auth.NormalizeEmail(req.Email)
	if err != nil {
		validationError(c, err.Error())
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		validationError(c, err.Error())
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		apierror.Internal(c, err)
		return
	}

	user := model.User{Email: email, PasswordHash: hash, Role: model.RoleReader}
	err = h.users.Create(c.Request.Context(), &user)
	if errors.Is(err, repository.ErrConflict) {
		apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeDuplicateEmail, "email already registered")
		return
	}
	if err != nil {
		apierror.Internal(c, err)
		return
	}
	c.JSON(http.StatusCreated, newUserResponse(user))
}

// Login handles POST /api/v1/auth/login. An unknown email and a wrong password give the
// same 401 and take the same time, so the response does not reveal which accounts exist.
func (h *AuthHandler) Login(c *gin.Context) {
	unauthorized := func() {
		apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "invalid credentials")
	}

	var req model.LoginRequest
	if err := decodeJSON(c, &req); err != nil || req.Password == "" {
		unauthorized()
		return
	}
	email, err := auth.NormalizeEmail(req.Email)
	if err != nil {
		unauthorized()
		return
	}

	user, err := h.users.GetByEmail(c.Request.Context(), email)
	if errors.Is(err, repository.ErrNotFound) {
		auth.CompareWithDummy(req.Password)
		unauthorized()
		return
	}
	if err != nil {
		apierror.Internal(c, err)
		return
	}
	if err := auth.ComparePassword(req.Password, user.PasswordHash); err != nil {
		unauthorized()
		return
	}

	token, err := auth.GenerateToken(user.ID, user.Role, tokenTTL)
	if err != nil {
		apierror.Internal(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "user": newUserResponse(user)})
}
