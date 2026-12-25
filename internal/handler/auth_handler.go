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
)

const tokenTTL = 24 * time.Hour

// credentials is all that registration and sign-in read from the body, so a client cannot
// choose its role.
type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Register handles POST /api/v1/auth/register. Every new account is a reader. Too many
// registrations from one client give 429 with Retry-After.
func (a *API) Register(c *gin.Context) {
	var req credentials
	if !decode(c, &req) {
		return
	}
	ip := c.ClientIP()
	if ok, wait := a.Registrations.Allow(ip); !ok {
		tooManyRequests(c, wait, "registrations from this address")
		return
	}
	user, err := auth.Register(c.Request.Context(), a.Store, req.Email, req.Password)
	if auth.IsInputError(err) {
		a.Registrations.Canceled(ip) // a typo does not count
		validationError(c, err.Error())
		return
	}
	a.Registrations.Attempted(ip)
	if errors.Is(err, auth.ErrEmailTaken) {
		apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeDuplicateEmail, err.Error())
		return
	}
	answer(c, http.StatusCreated, user, err)
}

// Login handles POST /api/v1/auth/login. An unknown email and a wrong password give the
// same 401 and take the same time, so the response does not reveal which accounts exist.
// Too many failures from one client give 429 with Retry-After.
func (a *API) Login(c *gin.Context) {
	unauthorized := func() {
		apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "invalid credentials")
	}

	var req credentials
	if err := readJSON(c, &req); err != nil || req.Password == "" {
		unauthorized()
		return
	}
	ip := c.ClientIP()
	if ok, wait := a.Logins.Allow(ip, req.Email); !ok {
		tooManyRequests(c, wait, "login attempts from this address")
		return
	}

	user, err := auth.Authenticate(c.Request.Context(), a.Store, req.Email, req.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		a.Logins.Failed(ip, req.Email)
		unauthorized()
		return
	}
	if err != nil {
		a.Logins.Canceled(ip, req.Email)
		fail(c, err)
		return
	}
	a.Logins.Succeeded(ip, req.Email)

	token, err := auth.GenerateToken(user.ID, user.Role, tokenTTL)
	answer(c, http.StatusOK, gin.H{"token": token, "user": user}, err)
}

// tooManyRequests answers 429 with Retry-After in whole seconds.
func tooManyRequests(c *gin.Context, wait time.Duration, what string) {
	retryAfter := strconv.Itoa(int(math.Ceil(wait.Seconds())))
	c.Header("Retry-After", retryAfter)
	apierror.Write(c, http.StatusTooManyRequests, apierror.CodeTooManyRequests,
		"too many "+what+", retry in "+retryAfter+" s")
}
