package handler

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// stubLoans remembers what the handler asks for and returns err.
type stubLoans struct {
	repository.LoanRepository
	err    error
	userID int
	dueAt  time.Time
	filter *repository.LoanFilter
}

func (s *stubLoans) Create(_ context.Context, _, userID int, dueAt time.Time) (model.Loan, error) {
	s.userID, s.dueAt = userID, dueAt
	return model.Loan{UserID: userID}, s.err
}

func (s *stubLoans) List(_ context.Context, filter repository.LoanFilter) ([]model.LoanDetails, error) {
	s.filter = &filter
	return []model.LoanDetails{}, s.err
}

func loanRouter(loans *stubLoans, users *fakeUsers) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := NewLoanHandler(loans, users)
	router := gin.New()
	router.POST("/loans", h.Create)
	router.GET("/loans", h.List)
	return router
}

func TestLoans_Create(t *testing.T) {
	const bob = 2
	tests := []struct {
		name       string
		body       string
		loanErr    error
		userErr    error
		wantStatus int
		wantCode   string
		wantText   string
	}{
		{name: "by email", body: `{"copy_id":1,"user_email":" Bob@Example.com "}`, wantStatus: 201},
		{name: "by id", body: `{"copy_id":1,"user_id":2}`, wantStatus: 201},
		{name: "null means not given", body: `{"copy_id":1,"user_id":2,"user_email":null}`, wantStatus: 201},
		{name: "no copy", body: `{"user_id":2}`, wantStatus: 422, wantCode: "validation_error", wantText: "copy_id"},
		{name: "bad copy id", body: `{"copy_id":0,"user_id":2}`, wantStatus: 422, wantCode: "validation_error", wantText: "copy_id"},
		{name: "no reader", body: `{"copy_id":1}`, wantStatus: 422, wantCode: "validation_error", wantText: "exactly one of"},
		{name: "two readers", body: `{"copy_id":1,"user_id":2,"user_email":"bob@example.com"}`, wantStatus: 422, wantCode: "validation_error", wantText: "exactly one of"},
		{name: "bad user id", body: `{"copy_id":1,"user_id":-1}`, wantStatus: 422, wantCode: "validation_error", wantText: "user_id"},
		{name: "bad email", body: `{"copy_id":1,"user_email":"bob"}`, wantStatus: 422, wantCode: "validation_error", wantText: "user_email"},
		{name: "unknown email", body: `{"copy_id":1,"user_email":"eve@example.com"}`, wantStatus: 422, wantCode: "invalid_reference", wantText: "user_email"},
		{name: "due date too far", body: `{"copy_id":1,"user_id":2,"due_days":91}`, wantStatus: 422, wantCode: "validation_error", wantText: "due_days"},
		{name: "copy on loan", body: `{"copy_id":1,"user_id":2}`, loanErr: repository.ErrConflict, wantStatus: 409, wantCode: "conflict", wantText: "not available"},
		{name: "unknown copy", body: `{"copy_id":1,"user_email":"bob@example.com"}`, loanErr: repository.ErrInvalidReference, wantStatus: 422, wantCode: "invalid_reference"},
		{name: "database failure", body: `{"copy_id":1,"user_email":"bob@example.com"}`, userErr: errors.New("connection lost"), wantStatus: 500, wantCode: "internal_server_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loans := &stubLoans{err: tt.loanErr}
			users := &fakeUsers{users: map[string]model.User{"bob@example.com": {ID: bob, Email: "bob@example.com"}}, err: tt.userErr}

			res := serve(t, loanRouter(loans, users), http.MethodPost, "/loans", tt.body)

			if res.Code != tt.wantStatus || !strings.Contains(res.Body.String(), tt.wantText) {
				t.Fatalf("status %d, body %s; want %d with %q", res.Code, res.Body.String(), tt.wantStatus, tt.wantText)
			}
			if tt.wantStatus != http.StatusCreated {
				if code := errorCode(t, res); code != tt.wantCode {
					t.Fatalf("code %q, want %q", code, tt.wantCode)
				}
				return
			}
			if days := time.Until(loans.dueAt).Hours() / 24; loans.userID != bob || days < 13.9 || days > 14 {
				t.Fatalf("lent to user %d for %.1f days, want user %d and 14 days", loans.userID, days, bob)
			}
		})
	}
}

func TestLoans_ListFilters(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		query string
		want  repository.LoanFilter
	}{
		{query: "", want: repository.LoanFilter{Limit: 10}},
		{query: "?active=true", want: repository.LoanFilter{Active: &yes, Limit: 10}},
		{query: "?active=false&page=3&limit=20", want: repository.LoanFilter{Active: &no, Offset: 40, Limit: 20}},
		{query: "?inventory_no=%20INV-1&user_email=Bob@Example.com", want: repository.LoanFilter{InventoryNo: "INV-1", UserEmail: "bob@example.com", Limit: 10}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			loans := &stubLoans{}
			res := serve(t, loanRouter(loans, nil), http.MethodGet, "/loans"+tt.query, "")
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != "[]" {
				t.Fatalf("status %d, body %s; want 200 []", res.Code, res.Body.String())
			}
			if loans.filter == nil || !reflect.DeepEqual(*loans.filter, tt.want) {
				t.Fatalf("filter = %+v, want %+v", loans.filter, tt.want)
			}
		})
	}
}

func TestLoans_ListRejectsBadFilters(t *testing.T) {
	tests := map[string]string{
		"?page=0":           "invalid_pagination",
		"?limit=x":          "invalid_pagination",
		"?active=maybe":     "validation_error",
		"?active=":          "validation_error",
		"?inventory_no=":    "validation_error",
		"?inventory_no=%00": "validation_error",
		"?user_email=bob":   "validation_error",
		"?user_email=":      "validation_error",
	}
	for query, wantCode := range tests {
		loans := &stubLoans{}
		res := serve(t, loanRouter(loans, nil), http.MethodGet, "/loans"+query, "")
		if res.Code != http.StatusBadRequest || errorCode(t, res) != wantCode {
			t.Errorf("GET /loans%s: status %d, body %s; want 400 %s", query, res.Code, res.Body.String(), wantCode)
		}
		if loans.filter != nil {
			t.Errorf("GET /loans%s: a bad filter must not reach the database", query)
		}
	}
}
