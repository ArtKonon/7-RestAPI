package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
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

func flatRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := NewFlatBookHandler()
	router := gin.New()
	router.POST("/books", h.Create)
	router.GET("/books", h.List)
	router.GET("/books/:id", h.Get)
	router.PUT("/books/:id", h.Update)
	router.DELETE("/books/:id", h.Delete)
	return router
}

func TestFlatBooks_HugePageIsEmptyNotAPanic(t *testing.T) {
	router := flatRouter()
	serve(t, router, http.MethodPost, "/books", `{"title":"t","isbn":"i","author":"a","category":"c"}`)

	for _, query := range []string{"?page=9223372036854775807", "?page=9223372036854775807&limit=100", "?page=99999999999999999999"} {
		res := serve(t, router, http.MethodGet, "/books"+query, "")
		if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != "[]" {
			t.Fatalf("GET /books%s: expected 200 [], got %d %s", query, res.Code, res.Body.String())
		}
	}
}

func TestFlatBooks_FilterIsExactAndCaseSensitive(t *testing.T) {
	router := flatRouter()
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
	router := flatRouter()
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
		"more than 1 MB":         valid + strings.Repeat(" ", maxBodyBytes),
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
