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
