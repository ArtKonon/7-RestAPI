package web

import (
	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/web/templates"
)

// AuthorsPage handles GET /authors?q=&page=. It lists the authors who have books. The
// search matches the name, the bio and the book titles.
func (h *Handler) AuthorsPage(c *gin.Context) {
	list := readList(c, "/authors")
	authors, err := h.Store.AuthorsWithBooks(c.Request.Context(), repository.AuthorFilter{
		Search: list.Query, Offset: offset(list), Limit: pageSize + 1,
		BookLimit: templates.BooksPerAuthor + 1, // the extra book tells that there are more
	})
	sendList(c, list, authors, err, templates.AuthorsPage)
}

// EditAuthorPage handles GET /authors/{id}/edit.
func (h *Handler) EditAuthorPage(c *gin.Context) {
	author, err := h.Store.Author(c.Request.Context(), pathID(c))
	if err != nil {
		sendError(c, err)
		return
	}
	sendAuthorForm(c, author, nil)
}

// UpdateAuthor handles POST /authors/{id}: it changes the name and the bio of one
// author. A refused form is shown again with the reason.
func (h *Handler) UpdateAuthor(c *gin.Context) {
	bio := c.PostForm("bio")
	author := model.Author{ID: pathID(c), FullName: c.PostForm("name"), Bio: &bio}
	if err := h.Store.UpdateAuthor(c.Request.Context(), author.ID, author); err != nil {
		sendAuthorForm(c, author, err)
		return
	}
	position, err := h.Store.AuthorPosition(c.Request.Context(), author.ID)
	openRow(c, "/authors", templates.AuthorRowID(author.ID), position, err)
}

// sendAuthorForm shows the form. err is the reason why it was not saved, or nil before the
// first submit.
func sendAuthorForm(c *gin.Context, author model.Author, err error) {
	problem, status := explain(c, err)
	render(c, status, templates.AuthorFormPage(author, problem, viewer(c)))
}
