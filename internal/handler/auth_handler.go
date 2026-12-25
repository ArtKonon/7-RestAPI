package handler

import (
	"net/http"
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

// Register handles POST /api/v1/auth/register. Every new account is a reader.
func (a *API) Register(c *gin.Context) {
	var req credentials
	if !decode(c, &req) {
		return
	}
	user, err := a.Auth.Register(c.Request.Context(), c.ClientIP(), req.Email, req.Password)
	answer(c, http.StatusCreated, user, err)
}

// Login handles POST /api/v1/auth/login. A body that is not JSON gets the same 401 as a
// wrong password.
func (a *API) Login(c *gin.Context) {
	var req credentials
	if readJSON(c, &req) != nil {
		apierror.Fail(c, auth.ErrInvalidCredentials)
		return
	}
	user, err := a.Auth.SignIn(c.Request.Context(), c.ClientIP(), req.Email, req.Password)
	if err != nil {
		apierror.Fail(c, err)
		return
	}
	token, err := a.Auth.Token(user, tokenTTL)
	answer(c, http.StatusOK, gin.H{"token": token, "user": user}, err)
}
