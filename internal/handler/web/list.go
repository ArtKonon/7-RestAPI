package web

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"libratrack/web/templates/partials"
)

// pageSize is the number of rows on a page of the book and author lists.
const pageSize = 50

// listRequest is the part of a list that the visitor asks for.
type listRequest struct {
	path  string // address of the list without a query, for example "/books"
	query string // text to search for; "" shows the whole list
	page  int    // number of the page, starting at 1
}

// parseListRequest reads ?q= and ?page=. A page that is not a number of 1 or more counts
// as page 1.
func parseListRequest(r *http.Request, path string) listRequest {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 || page > math.MaxInt/pageSize {
		page = 1
	}
	return listRequest{path: path, query: searchQuery(r), page: page}
}

// searchQuery returns the trimmed ?q= value without the characters that PostgreSQL
// rejects (a null character, invalid UTF-8), so any address gives a page.
func searchQuery(r *http.Request) string {
	query := strings.ReplaceAll(r.URL.Query().Get("q"), "\x00", "")
	return strings.TrimSpace(strings.ToValidUTF8(query, ""))
}

// offset is the number of rows on the pages before this one.
func (l listRequest) offset() int {
	return (l.page - 1) * pageSize
}

// address returns the address of another page of the same search.
func (l listRequest) address(page int) string {
	values := url.Values{}
	if l.query != "" {
		values.Set("q", l.query)
	}
	if page > 1 {
		values.Set("page", strconv.Itoa(page))
	}
	if len(values) == 0 {
		return l.path
	}
	return l.path + "?" + values.Encode()
}

// cutPage returns the rows of the page and the links to its neighbors. The caller reads
// pageSize+1 rows: the extra row only tells that there is a next page.
func cutPage[T any](rows []T, list listRequest) ([]T, partials.Pager) {
	pager := partials.Pager{Page: list.page}
	if list.page > 1 {
		pager.Previous = list.address(list.page - 1)
	}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		pager.Next = list.address(list.page + 1)
	}
	return rows, pager
}

// rowAddress returns the address of a row: the page of the whole list that shows it and
// the id of the row on that page. position is the place in the list, starting at 1.
func rowAddress(path, row string, position int) string {
	return listRequest{path: path}.address((position-1)/pageSize+1) + "#" + row
}
