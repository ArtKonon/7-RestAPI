package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// serve runs one request through an engine that the caller has set up.
func serve(t *testing.T, router *gin.Engine, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func errorCode(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || body.Error.Message == "" {
		t.Fatalf("expected the error envelope, got %d %s", res.Code, res.Body.String())
	}
	return body.Error.Code
}

func flatRouter() (*gin.Engine, *repository.InMemoryBookRepository) {
	gin.SetMode(gin.TestMode)
	repo := repository.NewInMemoryBookRepository()
	h := NewFlatBookHandler(repo)
	router := gin.New()
	router.POST("/books", h.Create)
	router.GET("/books", h.List)
	router.GET("/books/:id", h.Get)
	router.PUT("/books/:id", h.Update)
	router.DELETE("/books/:id", h.Delete)
	return router, repo
}

func TestFlatBooks_HugePageIsEmptyNotAPanic(t *testing.T) {
	router, _ := flatRouter()
	serve(t, router, http.MethodPost, "/books", `{"title":"t","isbn":"i","author":"a","category":"c"}`)

	for _, query := range []string{"?page=9223372036854775807", "?page=9223372036854775807&limit=100", "?page=99999999999999999999"} {
		res := serve(t, router, http.MethodGet, "/books"+query, "")
		if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != "[]" {
			t.Fatalf("GET /books%s: expected 200 [], got %d %s", query, res.Code, res.Body.String())
		}
	}
}

func TestFlatBooks_FilterIsExactAndCaseSensitive(t *testing.T) {
	router, _ := flatRouter()
	for _, category := range []string{"programming", "Programming", "programming "} {
		serve(t, router, http.MethodPost, "/books", `{"title":"t","isbn":"i","author":"a","category":"`+category+`"}`)
	}

	res := serve(t, router, http.MethodGet, "/books?category=programming", "")
	var books []map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &books); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(books) != 1 || books[0]["id"] != float64(1) {
		t.Fatalf("expected only book 1 to match exactly, got %s", res.Body.String())
	}
}

func TestFlatBooks_RejectsInvalidBodies(t *testing.T) {
	router, _ := flatRouter()
	valid := `{"title":"t","isbn":"i","author":"a","category":"c"}`
	bodies := map[string]string{
		"trailing data":          valid + ` {"x":1}`,
		"array":                  `[` + valid + `]`,
		"null":                   `null`,
		"empty":                  ``,
		"blank required field":   `{"title":"  ","isbn":"i","author":"a","category":"c"}`,
		"number as string":       `{"title":1,"isbn":"i","author":"a","category":"c"}`,
		"fractional year":        `{"title":"t","isbn":"i","author":"a","category":"c","published_year":1.5}`,
		"text as number":         `{"title":"t","isbn":"i","author":"a","category":"c","description":5}`,
		"null required field":    `{"title":null,"isbn":"i","author":"a","category":"c"}`,
		"missing required field": `{"isbn":"i","author":"a","category":"c"}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			res := serve(t, router, http.MethodPost, "/books", body)
			if res.Code != http.StatusUnprocessableEntity || errorCode(t, res) != "validation_error" {
				t.Fatalf("expected 422 validation_error, got %d %s", res.Code, res.Body.String())
			}
		})
	}
	if res := serve(t, router, http.MethodPost, "/books", valid+"\n"); res.Code != http.StatusCreated {
		t.Fatalf("trailing whitespace must be accepted, got %d %s", res.Code, res.Body.String())
	}
}

func TestFlatBooks_UpdateKeepsStatusAndPriceFromTheWebCatalog(t *testing.T) {
	router, repo := flatRouter()
	price := 9.99
	if _, err := repo.Create(context.Background(), model.Book{
		Title: "t", ISBN: "i", Status: model.BookStatusArchived, Price: &price,
		Category: model.Category{Name: "c"}, Authors: []model.Author{{FullName: "a"}},
	}); err != nil {
		t.Fatal(err)
	}

	res := serve(t, router, http.MethodPut, "/books/1", `{"title":"new","isbn":"i","author":"a","category":"c"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("PUT: expected 200, got %d %s", res.Code, res.Body.String())
	}
	got, _ := repo.GetByID(context.Background(), 1)
	if got.Title != "new" || got.Status != model.BookStatusArchived || got.Price == nil || *got.Price != price {
		t.Fatalf("status and price must survive a PUT, got %#v", got)
	}
}

// stubBooks returns err from every write and nothing from reads.
type stubBooks struct {
	repository.BookRepository
	err error
}

func (s stubBooks) Create(context.Context, model.Book) (model.Book, error) {
	return model.Book{}, s.err
}

func (s stubBooks) Update(context.Context, int, model.Book) (model.Book, error) {
	return model.Book{}, s.err
}

func (s stubBooks) Delete(context.Context, int) error { return s.err }

func TestBooks_ValidationAndErrorMapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	valid := `{"title":"t","isbn":"i","category_id":1,"author_ids":[1]}`
	// with returns valid with one more field; a later duplicate key wins in JSON.
	with := func(field string) string { return strings.TrimSuffix(valid, "}") + "," + field + "}" }
	long := strings.Repeat("x", 256)
	tests := []struct {
		name       string
		repoErr    error
		method     string
		target     string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "missing title", method: http.MethodPost, target: "/books", body: `{"isbn":"i","category_id":1,"author_ids":[1]}`, wantStatus: 422, wantCode: "validation_error"},
		{name: "empty author_ids", method: http.MethodPost, target: "/books", body: `{"title":"t","isbn":"i","category_id":1,"author_ids":[]}`, wantStatus: 422, wantCode: "validation_error"},
		{name: "negative author id", method: http.MethodPost, target: "/books", body: `{"title":"t","isbn":"i","category_id":1,"author_ids":[-1]}`, wantStatus: 422, wantCode: "validation_error"},
		{name: "unknown status", method: http.MethodPost, target: "/books", body: `{"title":"t","isbn":"i","category_id":1,"author_ids":[1],"status":"lost"}`, wantStatus: 422, wantCode: "validation_error"},
		{name: "negative price", method: http.MethodPost, target: "/books", body: `{"title":"t","isbn":"i","category_id":1,"author_ids":[1],"price":-1}`, wantStatus: 422, wantCode: "validation_error"},
		{name: "long title", method: http.MethodPost, target: "/books", body: with(`"title":"` + long + `"`), wantStatus: 422, wantCode: "validation_error"},
		{name: "long isbn", method: http.MethodPost, target: "/books", body: with(`"isbn":"` + long[:65] + `"`), wantStatus: 422, wantCode: "validation_error"},
		{name: "null character in the title", method: http.MethodPost, target: "/books", body: with(`"title":"a\u0000b"`), wantStatus: 422, wantCode: "validation_error"},
		{name: "null character in the description", method: http.MethodPost, target: "/books", body: with(`"description":"a\u0000b"`), wantStatus: 422, wantCode: "validation_error"},
		{name: "year over the INTEGER range", method: http.MethodPost, target: "/books", body: with(`"published_year":99999999999`), wantStatus: 422, wantCode: "validation_error"},
		{name: "year zero", method: http.MethodPost, target: "/books", body: with(`"published_year":0`), wantStatus: 422, wantCode: "validation_error"},
		{name: "value the database rejects", repoErr: repository.ErrInvalidValue, method: http.MethodPost, target: "/books", body: valid, wantStatus: 422, wantCode: "validation_error"},
		{name: "delete of a book on loan", repoErr: repository.ErrConflict, method: http.MethodDelete, target: "/books/5", wantStatus: 409, wantCode: "conflict"},
		{name: "delete of a missing book", repoErr: repository.ErrNotFound, method: http.MethodDelete, target: "/books/5", wantStatus: 404, wantCode: "not_found"},
		{name: "unknown reference", repoErr: repository.ErrInvalidReference, method: http.MethodPost, target: "/books", body: valid, wantStatus: 422, wantCode: "invalid_reference"},
		{name: "duplicate isbn", repoErr: repository.ErrConflict, method: http.MethodPost, target: "/books", body: valid, wantStatus: 409, wantCode: "conflict"},
		{name: "update of a missing book", repoErr: repository.ErrNotFound, method: http.MethodPut, target: "/books/5", body: valid, wantStatus: 404, wantCode: "not_found"},
		{name: "bad id before bad body", method: http.MethodPut, target: "/books/x", body: `{}`, wantStatus: 400, wantCode: "invalid_id"},
		{name: "internal error hides details", repoErr: context.DeadlineExceeded, method: http.MethodPost, target: "/books", body: valid, wantStatus: 500, wantCode: "internal_server_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewBookHandler(stubBooks{err: tt.repoErr})
			router := gin.New()
			router.POST("/books", h.Create)
			router.PUT("/books/:id", h.Update)
			router.DELETE("/books/:id", h.Delete)

			res := serve(t, router, tt.method, tt.target, tt.body)
			if res.Code != tt.wantStatus || errorCode(t, res) != tt.wantCode {
				t.Fatalf("expected %d %s, got %d %s", tt.wantStatus, tt.wantCode, res.Code, res.Body.String())
			}
			if strings.Contains(res.Body.String(), "deadline") {
				t.Fatalf("the response must not reveal internal errors: %s", res.Body.String())
			}
		})
	}
}

func TestBooks_ListRejectsBadCategoryID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/books", NewBookHandler(stubBooks{}).List)

	for _, query := range []string{"?category_id=abc", "?category_id=0", "?category=%FF", "?category=%00"} {
		res := serve(t, router, http.MethodGet, "/books"+query, "")
		if res.Code != http.StatusBadRequest || errorCode(t, res) != "validation_error" {
			t.Fatalf("GET /books%s: expected 400 validation_error, got %d %s", query, res.Code, res.Body.String())
		}
	}
}

type stubAuthors struct{ repository.AuthorRepository }

func (stubAuthors) Create(_ context.Context, author *model.Author) error {
	author.ID = 1
	return nil
}

type stubCategories struct{ repository.CategoryRepository }

func (stubCategories) Create(_ context.Context, category *model.Category) error {
	category.ID = 1
	return nil
}

func TestAuthorsAndCategories_CreateValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/authors", NewAuthorHandler(stubAuthors{}).Create)
	router.POST("/categories", NewCategoryHandler(stubCategories{}).Create)
	// The limit counts characters, as VARCHAR(255) does, not bytes.
	longest, tooLong := strings.Repeat("\u00e9", 255), strings.Repeat("\u00e9", 256)

	tests := []struct {
		name       string
		target     string
		body       string
		wantStatus int
	}{
		{name: "author", target: "/authors", body: `{"full_name":"` + longest + `","bio":"b"}`, wantStatus: 201},
		{name: "author without a name", target: "/authors", body: `{"bio":"b"}`, wantStatus: 422},
		{name: "author with a long name", target: "/authors", body: `{"full_name":"` + tooLong + `"}`, wantStatus: 422},
		{name: "null character in the bio", target: "/authors", body: `{"full_name":"a","bio":"a\u0000b"}`, wantStatus: 422},
		{name: "category", target: "/categories", body: `{"name":"` + longest + `"}`, wantStatus: 201},
		{name: "category without a name", target: "/categories", body: `{"name":" "}`, wantStatus: 422},
		{name: "category with a long name", target: "/categories", body: `{"name":"` + tooLong + `"}`, wantStatus: 422},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := serve(t, router, http.MethodPost, tt.target, tt.body)
			if res.Code != tt.wantStatus {
				t.Fatalf("expected %d, got %d %s", tt.wantStatus, res.Code, res.Body.String())
			}
			if tt.wantStatus == 422 && errorCode(t, res) != "validation_error" {
				t.Fatalf("expected validation_error, got %s", res.Body.String())
			}
		})
	}
}

type stubCopies struct {
	repository.CopyRepository
	err error
}

func (s stubCopies) Create(context.Context, *model.Copy) error { return s.err }

func TestCopies_CreateValidationAndUnknownBook(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name       string
		repoErr    error
		body       string
		wantStatus int
	}{
		{name: "default status", body: `{"inventory_no":"INV-1"}`, wantStatus: 201},
		{name: "missing inventory number", body: `{"status":"available"}`, wantStatus: 422},
		{name: "invalid status", body: `{"inventory_no":"INV-1","status":"broken"}`, wantStatus: 422},
		{name: "long inventory number", body: `{"inventory_no":"` + strings.Repeat("1", 101) + `"}`, wantStatus: 422},
		{name: "unknown book", repoErr: repository.ErrInvalidReference, body: `{"inventory_no":"INV-1"}`, wantStatus: 404},
		{name: "duplicate inventory number", repoErr: repository.ErrConflict, body: `{"inventory_no":"INV-1"}`, wantStatus: 409},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/books/:id/copies", NewCopyHandler(stubCopies{err: tt.repoErr}).Create)
			res := serve(t, router, http.MethodPost, "/books/1/copies", tt.body)
			if res.Code != tt.wantStatus {
				t.Fatalf("expected %d, got %d %s", tt.wantStatus, res.Code, res.Body.String())
			}
			if res.Code == 201 && !strings.Contains(res.Body.String(), `"status":"available"`) {
				t.Fatalf("the status must default to available: %s", res.Body.String())
			}
		})
	}
}
