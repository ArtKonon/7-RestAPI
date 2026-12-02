package handler

import (
	"math"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParseID(t *testing.T) {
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
			got, ok := parseID(tt.raw)
			if ok != tt.wantOK || (ok && got != tt.want) {
				t.Fatalf("parseID(%q) = %d, %v; want %d, %v", tt.raw, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestParsePagination(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		query  string
		want   pageWindow
		wantOK bool
	}{
		{query: "", want: pageWindow{Offset: 0, Limit: 10}, wantOK: true},
		{query: "?page=3&limit=20", want: pageWindow{Offset: 40, Limit: 20}, wantOK: true},
		{query: "?limit=1000", want: pageWindow{Offset: 0, Limit: 100}, wantOK: true},
		{query: "?page=9223372036854775807", want: pageWindow{Limit: 10, Empty: true}, wantOK: true},
		{query: "?page=99999999999999999999", want: pageWindow{Limit: 10, Empty: true}, wantOK: true},
		{query: "?limit=99999999999999999999", want: pageWindow{Offset: 0, Limit: 100}, wantOK: true},
		{query: "?page=0"},
		{query: "?page=-1"},
		{query: "?page=-99999999999999999999"},
		{query: "?limit=0"},
		{query: "?limit=1.5"},
		{query: "?page=abc"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/api/v1/books"+tt.query, nil)
			got, ok := parsePagination(c)
			if ok != tt.wantOK || got != tt.want {
				t.Fatalf("parsePagination(%q) = %+v, %v; want %+v, %v", tt.query, got, ok, tt.want, tt.wantOK)
			}
		})
	}
	if _, ok := positiveInt("9223372036854775807", 1); !ok {
		t.Fatalf("math.MaxInt64 (%d) must be a valid page", int64(math.MaxInt64))
	}
}
