package app_test

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"libratrack/internal/app"
	"libratrack/internal/auth"
	"libratrack/internal/config"
	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

// product is the server on a database schema of its own. The tests send requests and
// read the answers as a client does, so they check routes, access rules, handlers and
// SQL together.
type product struct {
	t      *testing.T
	db     *gorm.DB
	router http.Handler
}

// jwtSecret signs the tokens of the server in the tests.
const jwtSecret = "app-test-secret-0123456789abcdef"

func newProduct(t *testing.T) product {
	t.Helper()
	db := testdb.Schema(t)
	return product{t: t, db: db, router: app.NewRouterWithDB(db, config.Config{JWTSecret: jwtSecret})}
}

// newProductWithoutDB is for requests that do not reach the database: the router only
// stores the pointer. These tests also run without TEST_DATABASE_URL.
func newProductWithoutDB(t *testing.T) product {
	return product{t: t, router: app.NewRouterWithDB(&gorm.DB{}, config.Config{JWTSecret: jwtSecret})}
}

// newEmptyProduct is newProduct without the demo data. The ids start at 1.
func newEmptyProduct(t *testing.T) product {
	t.Helper()
	p := newProduct(t)
	p.exec("TRUNCATE books, authors, categories RESTART IDENTITY CASCADE")
	return p
}

// exec runs SQL that prepares or breaks the database.
func (p product) exec(sql string) {
	p.t.Helper()
	if err := p.db.Exec(sql).Error; err != nil {
		p.t.Fatalf("%s: %v", sql, err)
	}
}

// password is the password of every account that the tests create.
const password = "correct horse battery"

// passwordHash is computed once, because bcrypt is slow on purpose.
var passwordHash = sync.OnceValues(func() (string, error) { return auth.HashPassword(password) })

// account creates an account with the role and returns its id and a token.
func (p product) account(email, role string) (int, string) {
	p.t.Helper()
	hash, err := passwordHash()
	if err != nil {
		p.t.Fatalf("hash the password: %v", err)
	}
	user, err := repository.NewStore(p.db).CreateUser(context.Background(), model.User{Email: email, Role: role, PasswordHash: hash})
	if err != nil {
		p.t.Fatalf("create %s: %v", email, err)
	}
	return user.ID, newToken(p.t, jwtSecret, user.ID)
}

// newToken returns a token as the server with this secret issues it.
func newToken(t *testing.T, secret string, userID int) string {
	t.Helper()
	token, err := auth.NewService(repository.NewStore(nil), secret).Token(model.User{ID: userID}, time.Hour)
	if err != nil {
		t.Fatalf("token for the user %d: %v", userID, err)
	}
	return token
}

// addBook stores a book of the category Fiction and returns its id. The title is the
// ISBN too.
func (p product) addBook(title string, authors ...string) int {
	p.t.Helper()
	book := model.Book{Title: title, ISBN: title, Category: model.Category{Name: "Fiction"}}
	for _, name := range authors {
		book.Authors = append(book.Authors, model.Author{FullName: name})
	}
	created, err := repository.NewStore(p.db).CreateBook(context.Background(), book)
	if err != nil {
		p.t.Fatalf("add the book %q: %v", title, err)
	}
	return created.ID
}

// send makes a request to the JSON API; an empty token means no Authorization header.
func (p product) send(token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	p.router.ServeHTTP(res, req)
	return res
}

// want makes a request to /api/v1, checks the status and decodes the answer into out.
func (p product) want(status int, token, method, path, body string, out any) {
	p.t.Helper()
	res := p.send(token, method, "/api/v1"+path, body)
	if res.Code != status {
		p.t.Fatalf("%s %s: status %d, want %d; body %s", method, path, res.Code, status, res.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
			p.t.Fatalf("%s %s: decode %s: %v", method, path, res.Body.String(), err)
		}
	}
}

// request is a call of the JSON API that must fail. word is a part of the message, in
// lower case: the client has to see what to correct.
type request struct{ method, path, body, word string }

// refuses checks the status and the error code that the requests get.
func (p product) refuses(token string, status int, code string, requests ...request) {
	p.t.Helper()
	for _, r := range requests {
		res := p.send(token, r.method, "/api/v1"+r.path, r.body)
		message, found := strings.CutPrefix(res.Body.String(), `{"error":{"code":"`+code+`","message":"`)
		if res.Code != status || !found || !strings.Contains(strings.ToLower(message), r.word) {
			p.t.Errorf("%s %s %.120s\ngot %d %s, want %d %s with %q", r.method, r.path, r.body, res.Code, res.Body.String(), status, code, r.word)
		}
	}
}

// sessionCookie is the cookie that the sign-in form sets.
const sessionCookie = "libratrack_session"

// browse sends a request as a browser does. The session cookie holds the same kind of
// token as the API uses; an empty token means a visitor.
func (p product) browse(token string, req *http.Request) *httptest.ResponseRecorder {
	if token != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	}
	res := httptest.NewRecorder()
	p.router.ServeHTTP(res, req)
	return res
}

// open requests a page.
func (p product) open(token, path string) *httptest.ResponseRecorder {
	return p.browse(token, httptest.NewRequest(http.MethodGet, path, nil))
}

// submit posts a web form.
func (p product) submit(token, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return p.browse(token, req)
}

// formField matches an input, a text area or a select: its name and the value it shows.
var formField = regexp.MustCompile(`(?s)<input[^>]* name="([^"]+)"(?:[^>]* value="([^"]*)")?` +
	`|<textarea[^>]* name="([^"]+)"[^>]*>([^<]*)` +
	`|<select[^>]* name="([^"]+)".*?<option value="([^"]*)" selected>`)

// filled returns the fields of a page as a browser sends them when the user changes
// nothing.
func filled(page string) url.Values {
	form := url.Values{}
	for _, match := range formField.FindAllStringSubmatch(page, -1) {
		name, value := match[1]+match[3]+match[5], match[2]+match[4]+match[6] // one kind matched, the others are empty
		form.Set(name, strings.ReplaceAll(html.UnescapeString(value), "\n", "\r\n"))
	}
	return form
}
