package web

import (
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/gin-gonic/gin"

	"libratrack/web/templates"
)

// pageSize is the number of rows on a page of the book and author lists.
const pageSize = 50

// readList reads what the visitor asks for: ?q= and ?page=. A page that is not a number
// of 1 or more counts as page 1.
func readList(c *gin.Context, path string) templates.List {
	page, err := strconv.Atoi(c.Query("page"))
	if err != nil || page < 1 || page > math.MaxInt/pageSize {
		page = 1
	}
	return templates.List{Path: path, Query: cleanSearch(c.Query("q")), Page: page}
}

// cleanSearch returns the text to search for without spaces around it and without the
// characters that PostgreSQL rejects (a null character, invalid UTF-8), so any address
// gives a page.
func cleanSearch(text string) string {
	return strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), ""))
}

// offset is the number of rows on the pages before this one.
func offset(list templates.List) int {
	return (list.Page - 1) * pageSize
}

// sendList shows one page of a list. rows are pageSize+1 rows of the store: the extra row
// only tells that there is a next page. Beyond the last page the visitor goes back to the
// first one.
func sendList[T any](c *gin.Context, list templates.List, rows []T, err error,
	page func([]T, templates.List, templates.Viewer) templ.Component) {
	if err != nil {
		sendError(c, err)
		return
	}
	if len(rows) == 0 && list.Page > 1 {
		c.Redirect(http.StatusSeeOther, list.Address(1))
		return
	}
	if len(rows) > pageSize {
		rows, list.More = rows[:pageSize], true
	}
	render(c, http.StatusOK, page(rows, list, viewer(c)))
}

// openRow opens the page of the whole list that shows a saved row. position is the place
// of the row in the list, starting at 1. When the store cannot tell it, the record is
// saved all the same, so the first page opens.
func openRow(c *gin.Context, path, row string, position int, err error) {
	if err != nil {
		_ = c.Error(err)
	}
	page := (position-1)/pageSize + 1
	c.Redirect(http.StatusSeeOther, templates.List{Path: path}.Address(page)+"#"+row)
}
