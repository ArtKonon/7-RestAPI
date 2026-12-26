package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
	"libratrack/internal/middleware"
	"libratrack/internal/model"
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
	a.sendToken(c, user, err)
}

// ChangePassword handles PUT /api/v1/me/password. It ends every sign-in of the account, so
// the client gets a new token. A wrong current password is a 422 and not a 401: a 401 means
// that the token does not work any more.
func (a *API) ChangePassword(c *gin.Context) {
	var req struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !decode(c, &req) {
		return
	}
	user, err := a.Auth.ChangePassword(c.Request.Context(), c.ClientIP(), c.GetString(middleware.ContextEmail), req.Current, req.New)
	a.sendToken(c, user, err)
}

// sendToken writes the account and a new token for it, or the error.
func (a *API) sendToken(c *gin.Context, user model.User, err error) {
	if err != nil {
		apierror.Fail(c, err)
		return
	}
	token, err := a.Auth.Token(user, tokenTTL)
	answer(c, http.StatusOK, gin.H{"token": token, "user": user}, err)
}
