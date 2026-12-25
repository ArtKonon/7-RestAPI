package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// requestTo returns the context of one request and the recorder of its answer.
func requestTo(target string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	res := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(res)
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	return c, res
}

func TestPathID(t *testing.T) {
	tests := []struct {
		raw    string
		want   int
		wantOK bool
	}{
		{raw: "0", want: 0, wantOK: true},
		{raw: "42", want: 42, wantOK: true},
		{raw: "4294967295", want: 4294967295, wantOK: true},
		{raw: "4294967296"},
		{raw: "-1"},
		{raw: "+1"},
		{raw: "1.5"},
		{raw: "abc"},
		{raw: "1=1"},
		{raw: ""},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			c, res := requestTo("/")
			c.AddParam("id", tt.raw)
			got, ok := pathID(c)
			if ok != tt.wantOK || (ok && got != tt.want) {
				t.Fatalf("pathID(%q) = %d, %v; want %d, %v", tt.raw, got, ok, tt.want, tt.wantOK)
			}
			if !ok && (res.Code != http.StatusBadRequest || errorCode(t, res) != "invalid_id") {
				t.Fatalf("pathID(%q) answers %d %s; want 400 invalid_id", tt.raw, res.Code, res.Body.String())
			}
		})
	}
}

func TestPagination(t *testing.T) {
	tests := []struct {
		query         string
		offset, limit int
		wantOK        bool
	}{
		{query: "", offset: 0, limit: 10, wantOK: true},
		{query: "?page=&limit=", offset: 0, limit: 10, wantOK: true},
		{query: "?page=3&limit=20", offset: 40, limit: 20, wantOK: true},
		{query: "?limit=1000", offset: 0, limit: 100, wantOK: true},
		{query: "?limit=99999999999999999999", offset: 0, limit: 100, wantOK: true},
		// The offset of a huge page stays below 9223372036854775807, the largest int.
		{query: "?page=9223372036854775807", offset: 922337203685477570, limit: 10, wantOK: true},
		{query: "?page=9223372036854775807&limit=100", offset: 9223372036854775700, limit: 100, wantOK: true},
		{query: "?page=99999999999999999999", offset: 922337203685477570, limit: 10, wantOK: true},
		{query: "?page=0"},
		{query: "?page=-1"},
		{query: "?page=-99999999999999999999"},
		{query: "?limit=0"},
		{query: "?limit=1.5"},
		{query: "?page=abc"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			c, res := requestTo("/api/v1/books" + tt.query)
			offset, limit, ok := pagination(c)
			if ok != tt.wantOK || offset != tt.offset || limit != tt.limit {
				t.Fatalf("pagination(%q) = %d, %d, %v; want %d, %d, %v", tt.query, offset, limit, ok, tt.offset, tt.limit, tt.wantOK)
			}
			if !ok && (res.Code != http.StatusBadRequest || errorCode(t, res) != "invalid_pagination") {
				t.Fatalf("pagination(%q) answers %d %s; want 400 invalid_pagination", tt.query, res.Code, res.Body.String())
			}
		})
	}
}
