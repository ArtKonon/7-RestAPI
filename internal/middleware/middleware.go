// Package middleware holds logging, panic recovery, CORS, authentication and RBAC.
package middleware

import (
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"runtime/debug"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
)

// WithoutZone removes the zone from a link-local IPv6 address of the client:
// "fe80::1%en0" becomes "fe80::1". gin cannot read an address with a zone, so the log and
// the limits would get an empty one.
func WithoutZone(c *gin.Context) {
	if addr, err := netip.ParseAddrPort(c.Request.RemoteAddr); err == nil {
		c.Request.RemoteAddr = netip.AddrPortFrom(addr.Addr().WithZone(""), addr.Port()).String()
	}
}

// Logger writes one line per request. It never logs bodies, which hold passwords, or
// query strings, which hold searches and the emails of readers. The path stays escaped,
// so a line break in it cannot start a false line. The clock of the start page is left
// out: every open page asks for it every 2 seconds.
func Logger() gin.HandlerFunc {
	return gin.LoggerWithConfig(gin.LoggerConfig{SkipPaths: []string{"/clock"}, Formatter: func(param gin.LogFormatterParams) string {
		return fmt.Sprintf("%s - [%s] \"%s %s %s %d %s \"%s\" %s\n",
			param.ClientIP,
			param.TimeStamp.Format(time.RFC3339),
			param.Method,
			param.Request.URL.EscapedPath(),
			param.Request.Proto,
			param.StatusCode,
			param.Latency,
			param.Request.UserAgent(),
			param.ErrorMessage,
		)
	}})
}

// Recovery turns a panic into a 500 with the generic error envelope. The panic value
// and the stack trace go only to the log. The writer is nil because the own log of gin
// would repeat the panic and, in debug mode, add the request with its session cookie.
func Recovery() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		log.Printf("panic recovered: %v\n%s", recovered, debug.Stack())
		apierror.Write(c, http.StatusInternalServerError, apierror.CodeInternal, "internal server error")
	})
}

// CORS allows any origin and answers preflight requests with 204.
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.Writer.Header()
		header.Set("Access-Control-Allow-Origin", "*")
		header.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		header.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		header.Set("Access-Control-Max-Age", "86400")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
