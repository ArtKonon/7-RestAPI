// Package app wires the store, the middleware and the handlers into an http.Handler.
package app

import (
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"libratrack/internal/apierror"
	"libratrack/internal/config"
	"libratrack/internal/handler"
	webhandler "libratrack/internal/handler/web"
	"libratrack/internal/middleware"
	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
	"libratrack/swagger"
	webasset "libratrack/web"
)

// NewRouter returns the API of the course contract (docs/assignment.md, section 3). Every
// call has its own, empty storage in memory. Only the course autotests use this function;
// the server runs NewRouterWithDB.
func NewRouter() http.Handler {
	router := newBaseRouter(nil)
	books := handler.NewFlatBookHandler()
	api := router.Group("/api/v1")
	api.POST("/books", books.Create)
	api.GET("/books", books.List)
	api.GET("/books/:id", books.Get)
	api.PUT("/books/:id", books.Update)
	api.DELETE("/books/:id", books.Delete)
	return router
}

// NewRouterWithDB returns the server: the JSON API and the HTML pages on PostgreSQL. It
// only stores db, so tests can call it with a zero gorm.DB.
func NewRouterWithDB(db *gorm.DB, cfg config.Config) http.Handler {
	store := repository.NewStore(db)
	// One limiter of each kind for the API and the HTML forms, so both entry points
	// count the same attempts.
	logins := ratelimit.NewLoginLimiter()
	registrations := ratelimit.NewRegistrationLimiter()

	router := newBaseRouter(cfg.TrustedProxies)
	registerAPIRoutes(router.Group("/api/v1"), &handler.API{Store: store, Logins: logins, Registrations: registrations})
	registerWebRoutes(router, &webhandler.Handler{Store: store, Logins: logins, Registrations: registrations})
	return router
}

// registerAPIRoutes mounts the JSON API: a group of routes for each kind of client.
func registerAPIRoutes(api *gin.RouterGroup, h *handler.API) {
	// Public: catalog reads, registration and login.
	api.GET("/books", h.ListBooks)
	api.GET("/books/:id", h.GetBook)
	api.GET("/books/:id/copies", h.ListCopies)
	api.GET("/books/:id/availability", h.GetAvailability)
	api.GET("/categories", h.ListCategories)
	api.GET("/categories/:id", h.GetCategory)
	api.GET("/authors", h.ListAuthors)
	api.GET("/authors/:id", h.GetAuthor)
	api.POST("/auth/register", h.Register)
	api.POST("/auth/login", h.Login)

	// Any signed-in user. The role comes from the database, not from the token.
	signedIn := api.Group("", middleware.AuthMiddleware(h.Store))
	signedIn.GET("/me/loans", h.MyLoans)

	// Librarian or admin: every change of the catalog, and the loans.
	staff := signedIn.Group("", middleware.RequireRole(model.RoleLibrarian, model.RoleAdmin))
	staff.POST("/books", h.CreateBook)
	staff.PUT("/books/:id", h.UpdateBook)
	staff.DELETE("/books/:id", h.DeleteBook)
	staff.POST("/books/:id/copies", h.CreateCopy)
	staff.POST("/categories", h.CreateCategory)
	staff.POST("/authors", h.CreateAuthor)
	staff.GET("/loans", h.ListLoans)
	staff.POST("/loans", h.CreateLoan)
	staff.POST("/loans/:id/return", h.ReturnLoan)

	// Admin only.
	admin := signedIn.Group("", middleware.RequireRole(model.RoleAdmin))
	admin.GET("/users", h.ListUsers)
	admin.PUT("/users/:id/role", h.UpdateRole)
}

// newBaseRouter sets up middleware (with the security headers), JSON 404/405 answers,
// /health and Swagger.
// trustedProxies may report the client address in X-Forwarded-For; gin trusts every
// proxy by default, so an empty list must be set explicitly.
func newBaseRouter(trustedProxies []string) *gin.Engine {
	router := gin.New()
	router.HandleMethodNotAllowed = true
	if err := router.SetTrustedProxies(trustedProxies); err != nil {
		// config.Load validates TRUSTED_PROXIES; trusting no proxy is the safe fallback.
		log.Printf("warning: invalid trusted proxies %v: %v; trusting none", trustedProxies, err)
		_ = router.SetTrustedProxies(nil)
	}
	router.Use(middleware.Logger(), middleware.Recovery(), middleware.SecurityHeaders(), middleware.CORS())

	router.NoRoute(func(c *gin.Context) {
		apierror.Write(c, http.StatusNotFound, apierror.CodeNotFound, "route not found")
	})
	router.NoMethod(func(c *gin.Context) {
		apierror.Write(c, http.StatusMethodNotAllowed, apierror.CodeMethodNotAllowed, "method not allowed")
	})

	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	mountSwagger(router)
	return router
}

// swaggerContentTypes maps the embedded Swagger files to their types; nosniff makes
// browsers trust only this header.
var swaggerContentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".yaml": "application/yaml; charset=utf-8",
}

// mountSwagger serves the embedded Swagger UI at /swagger/index.html and the
// specification at /swagger/openapi.yaml, with a policy that allows the Swagger UI CDN.
func mountSwagger(router *gin.Engine) {
	router.GET("/swagger", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/swagger/index.html")
	})
	router.GET("/swagger/*file", func(c *gin.Context) {
		name := strings.TrimPrefix(c.Param("file"), "/")
		if name == "" {
			name = "index.html"
		}
		data, err := swagger.Files.ReadFile(name)
		if err != nil {
			apierror.Write(c, http.StatusNotFound, apierror.CodeNotFound, "file not found")
			return
		}
		contentType, ok := swaggerContentTypes[path.Ext(name)]
		if !ok {
			contentType = "application/octet-stream"
		}
		c.Header("Content-Security-Policy", middleware.SwaggerContentSecurityPolicy)
		c.Data(http.StatusOK, contentType, data)
	})
}

// registerWebRoutes mounts the HTML catalog. The pages that change the catalog go
// through h.RequireEditor, and every form post is checked against cross-site requests.
func registerWebRoutes(router *gin.Engine, h *webhandler.Handler) {
	router.GET("/static/*filepath", gin.WrapH(http.StripPrefix("/static/", http.FileServer(http.FS(webasset.AssetFS)))))

	pages := router.Group("", crossOriginGuard())
	pages.GET("/", wrap(h.StartPage))
	pages.GET("/clock", wrap(h.Clock))
	pages.GET("/books", wrap(h.ListBooksPage))
	pages.GET("/authors", wrap(h.AuthorsPage))
	pages.GET("/login", wrap(h.LoginPage))
	pages.POST("/login", wrap(h.Login))
	pages.POST("/logout", wrap(h.Logout))
	pages.GET("/register", wrap(h.RegisterPage))
	pages.POST("/register", wrap(h.Register))

	pages.GET("/books/new", wrap(h.RequireEditor(h.NewBookPage)))
	pages.GET("/books/:id/edit", wrap(h.RequireEditor(h.EditBookPage)))
	pages.GET("/authors/:id/edit", wrap(h.RequireEditor(h.EditAuthorPage)))
	pages.POST("/books", wrap(h.RequireEditor(h.CreateBook)))
	pages.POST("/books/:id", wrap(h.RequireEditor(h.UpdateBook)))
	pages.DELETE("/books/:id", wrap(h.RequireEditor(h.DeleteBook)))
	pages.POST("/authors/:id", wrap(h.RequireEditor(h.UpdateAuthor)))
}

// crossOriginGuard rejects state-changing requests that a browser sends from another
// site (CSRF). It uses the Sec-Fetch-Site and Origin headers, so the forms need no
// token. Safe methods (GET, HEAD, OPTIONS) always pass.
func crossOriginGuard() gin.HandlerFunc {
	protection := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if err := protection.Check(c.Request); err != nil {
			c.String(http.StatusForbidden, "cross-origin request rejected")
			c.Abort()
			return
		}
		c.Next()
	}
}

// wrap adapts a net/http handler to gin. It copies the gin path parameters into
// r.PathValue and the client address (resolved with the trusted proxies) into the
// request context, so the web handlers stay plain net/http code.
func wrap(fn http.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, param := range c.Params {
			c.Request.SetPathValue(param.Key, param.Value)
		}
		req := c.Request.WithContext(webhandler.WithClientIP(c.Request.Context(), c.ClientIP()))
		fn(c.Writer, req)
	}
}
