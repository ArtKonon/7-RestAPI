package web

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/web/templates"
)

// RegisterPage handles GET /register?next=.
func (h *Handler) RegisterPage(c *gin.Context) {
	form := templates.AccountForm{Next: safeNext(c.Query("next"))}
	render(c, http.StatusOK, templates.RegisterPage(form, "", viewer(c)))
}

// Register handles POST /register. The new account is a reader and is signed in at once. A
// refused form is shown again with the reason and without the passwords.
func (h *Handler) Register(c *gin.Context) {
	form, password := readAccountForm(c), c.PostForm("password")
	if password != c.PostForm("password_confirm") {
		render(c, http.StatusUnprocessableEntity, templates.RegisterPage(form, "The passwords do not match.", viewer(c)))
		return
	}
	user, err := h.Auth.Register(c.Request.Context(), c.ClientIP(), form.Email, password)
	if err != nil {
		problem, status := explain(c, err)
		render(c, status, templates.RegisterPage(form, problem, viewer(c)))
		return
	}
	h.startSession(c, user, form.Next)
}

// AccountPage handles GET /account. The address has ?changed after a change of the password.
func (h *Handler) AccountPage(c *gin.Context) {
	_, changed := c.GetQuery("changed")
	render(c, http.StatusOK, templates.AccountPage("", changed, viewer(c)))
}

// ChangePassword handles POST /account. The change ends every sign-in of the account, so
// this browser gets a new session.
func (h *Handler) ChangePassword(c *gin.Context) {
	password := c.PostForm("password")
	if password != c.PostForm("password_confirm") {
		render(c, http.StatusUnprocessableEntity, templates.AccountPage("The passwords do not match.", false, viewer(c)))
		return
	}
	user, err := h.Auth.ChangePassword(c.Request.Context(), c.ClientIP(), viewer(c).Email, c.PostForm("current_password"), password)
	if err != nil {
		problem, status := explain(c, err)
		render(c, status, templates.AccountPage(problem, false, viewer(c)))
		return
	}
	h.startSession(c, user, "/account?changed")
}
