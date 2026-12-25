package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"libratrack/internal/config"
)

// The login limiter counts by client address, so a client must not be able to set
// its own address with X-Forwarded-For unless the request came through a trusted proxy.
func TestClientIPTrustsOnlyConfiguredProxies(t *testing.T) {
	tests := []struct {
		name    string
		proxies []string
		peer    string
		want    string
	}{
		{name: "no trusted proxy", proxies: nil, peer: "203.0.113.7:4000", want: "203.0.113.7"},
		{name: "request through a trusted proxy", proxies: []string{"10.0.0.0/8"}, peer: "10.1.2.3:4000", want: "198.51.100.9"},
		{name: "request from an untrusted peer", proxies: []string{"10.0.0.0/8"}, peer: "203.0.113.7:4000", want: "203.0.113.7"},
		{name: "IPv6", proxies: nil, peer: "[2001:db8::7]:4000", want: "2001:db8::7"},
		{name: "a link-local address without its zone", proxies: nil, peer: "[fe80::1%en0]:4000", want: "fe80::1"},
		{name: "invalid proxy list falls back to none", proxies: []string{"not-an-ip"}, peer: "10.1.2.3:4000", want: "10.1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouterWithDB(&gorm.DB{}, config.Config{JWTSecret: "secret", TrustedProxies: tt.proxies}).(*gin.Engine)
			router.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
			req := httptest.NewRequest(http.MethodGet, "/ip", nil)
			req.RemoteAddr = tt.peer
			req.Header.Set("X-Forwarded-For", "198.51.100.9")
			res := httptest.NewRecorder()

			router.ServeHTTP(res, req)

			if got := res.Body.String(); got != tt.want {
				t.Fatalf("ClientIP = %q, want %q", got, tt.want)
			}
		})
	}
}
