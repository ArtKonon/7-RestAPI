package handler

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
)

const tokenTTL = 24 * time.Hour

// AuthHandler serves registration and login.
type AuthHandler struct {
	users   repository.UserRepository
	limiter *ratelimit.LoginLimiter
}

// NewAuthHandler returns a handler backed by users. limiter throttles failed logins;
// nil turns throttling off.
func NewAuthHandler(users repository.UserRepository, limiter *ratelimit.LoginLimiter) *AuthHandler {
	return &AuthHandler{users: users, limiter: limiter}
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
// the body (model.RegisterRequest); every new account is a reader (auth.Register).
func (h *AuthHandler) Register(c *gin.Context) {
	var req model.RegisterRequest
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	user, err := auth.Register(c.Request.Context(), h.users, req.Email, req.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidEmail), errors.Is(err, auth.ErrInvalidPassword):
		validationError(c, err.Error())
	case errors.Is(err, auth.ErrEmailTaken):
		apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeDuplicateEmail, err.Error())
	case err != nil:
		apierror.Internal(c, err)
	default:
		c.JSON(http.StatusCreated, newUserResponse(user))
	}
}

// Login handles POST /api/v1/auth/login. An unknown email and a wrong password give the
// same 401 and take the same time, so the response does not reveal which accounts exist.
// Too many failures from one client give 429 with Retry-After.
func (h *AuthHandler) Login(c *gin.Context) {
	unauthorized := func() {
		apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "invalid credentials")
	}

	var req model.LoginRequest
	if err := decodeJSON(c, &req); err != nil || req.Password == "" {
		unauthorized()
		return
	}
	ip := c.ClientIP()
	if h.limiter != nil {
		if ok, wait := h.limiter.Allow(ip, req.Email); !ok {
			retryAfter := int(math.Ceil(wait.Seconds()))
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			apierror.Write(c, http.StatusTooManyRequests, apierror.CodeTooManyRequests,
				"too many failed login attempts, retry in "+strconv.Itoa(retryAfter)+" seconds")
			return
		}
	}

	user, err := auth.Authenticate(c.Request.Context(), h.users, req.Email, req.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		if h.limiter != nil {
			h.limiter.Failed(ip, req.Email)
		}
		unauthorized()
		return
	}
	if err != nil {
		apierror.Internal(c, err)
		return
	}
	if h.limiter != nil {
		h.limiter.Succeeded(ip, req.Email)
	}

	token, err := auth.GenerateToken(user.ID, user.Role, tokenTTL)
	if err != nil {
		apierror.Internal(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "user": newUserResponse(user)})
}
