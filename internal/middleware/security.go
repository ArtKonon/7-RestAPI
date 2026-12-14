package middleware

import "github.com/gin-gonic/gin"

// ContentSecurityPolicy lets pages load scripts, styles, images and requests only
// from this server and run no inline script, so injected markup cannot run code.
// frame-ancestors 'none' stops other sites from showing the pages in a frame
// (clickjacking); form-action keeps form posts on this server.
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	"img-src 'self' data:; connect-src 'self'; form-action 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; object-src 'none'"

// SwaggerContentSecurityPolicy is the policy of the Swagger UI pages: Swagger UI comes
// from cdn.jsdelivr.net (pinned with integrity hashes) and sets inline styles.
const SwaggerContentSecurityPolicy = "default-src 'self'; script-src 'self' https://cdn.jsdelivr.net; " +
	"style-src 'self' 'unsafe-inline' https://cdn.jsdelivr.net; img-src 'self' data:; " +
	"connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'"

// SecurityHeaders sets the browser protections on every response: the
// Content-Security-Policy above, X-Frame-Options for browsers without
// frame-ancestors, nosniff so a response is used only as its Content-Type says, and
// a Referrer-Policy that sends no page address to other sites. A handler may replace
// the policy for its own pages (Swagger UI does).
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.Writer.Header()
		header.Set("Content-Security-Policy", ContentSecurityPolicy)
		header.Set("X-Frame-Options", "DENY")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		c.Next()
	}
}
