// Package app wires handlers, middleware and repositories into an http.Handler.
package app

import (
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"libratrack/internal/apierror"
	"libratrack/internal/handler"
	webhandler "libratrack/internal/handler/web"
	"libratrack/internal/middleware"
	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
	"libratrack/swagger"
	webasset "libratrack/web"
)

// NewRouter returns the course-contract API (docs/assignment.md, section 3) on a new, empty
// in-memory store, plus the HTML catalog on the same store. Every call has its own
// storage. The autotests use only this function.
func NewRouter() http.Handler {
	books := repository.NewInMemoryBookRepository()
	router := newBaseRouter(nil)

	flat := handler.NewFlatBookHandler(books)
	api := router.Group("/api/v1")
	api.POST("/books", flat.Create)
	api.GET("/books", flat.List)
	api.GET("/books/:id", flat.Get)
	api.PUT("/books/:id", flat.Update)
	api.DELETE("/books/:id", flat.Delete)

	registerWebRoutes(router, webhandler.NewHandler(books))
	return router
}

// Option configures NewRouterWithDB.
type Option func(*options)

type options struct {
	requireAuthForWrites bool
	trustedProxies       []string
}

// WithAuthForWrites lets only librarians and admins change the catalog: the API
// needs their bearer token and the HTML forms need their sign-in session. Without it
// these routes are public. cmd/api turns it on unless REQUIRE_AUTH_FOR_WRITES=false.
func WithAuthForWrites(enabled bool) Option {
	return func(o *options) { o.requireAuthForWrites = enabled }
}

// WithTrustedProxies names the reverse proxies (IPs or CIDRs) whose X-Forwarded-For
// header gives the client address. Without it the peer address is the client
// address, so a client cannot fake its address to get around the login limit.
func WithTrustedProxies(proxies []string) Option {
	return func(o *options) { o.trustedProxies = proxies }
}

// NewRouterWithDB returns the server API on PostgreSQL. It only stores db, so it can
// be called with a zero gorm.DB in tests.
func NewRouterWithDB(db *gorm.DB, opts ...Option) http.Handler {
	var o options
	for _, opt := range opts {
		opt(&o)
	}

	books := repository.NewGormBookRepository(db)
	bookHandler := handler.NewBookHandler(books)
	categoryHandler := handler.NewCategoryHandler(repository.NewCategoryRepository(db))
	authorHandler := handler.NewAuthorHandler(repository.NewAuthorRepository(db))
	copyHandler := handler.NewCopyHandler(repository.NewCopyRepository(db))
	users := repository.NewUserRepository(db)
	// One limiter of each kind for the API and the HTML forms, so both entry points
	// count the same attempts.
	loginLimiter := ratelimit.NewLoginLimiter()
	registrationLimiter := ratelimit.NewRegistrationLimiter()
	authHandler := handler.NewAuthHandler(users, loginLimiter, registrationLimiter)
	userHandler := handler.NewUserHandler(users)
	loanHandler := handler.NewLoanHandler(repository.NewLoanRepository(db), users)

	// authenticated reads the account of the token, so roles come from the database.
	authenticated := middleware.AuthMiddleware(users)
	staffOnly := []gin.HandlerFunc{authenticated, middleware.RequireRole(model.RoleLibrarian, model.RoleAdmin)}
	var catalogWriteGuard []gin.HandlerFunc
	if o.requireAuthForWrites {
		catalogWriteGuard = staffOnly
	}

	router := newBaseRouter(o.trustedProxies)
	api := router.Group("/api/v1")

	// Public: catalog reads, registration and login.
	api.GET("/books", bookHandler.List)
	api.GET("/books/:id", bookHandler.Get)
	api.GET("/books/:id/copies", copyHandler.List)
	api.GET("/books/:id/availability", copyHandler.Availability)
	api.GET("/categories", categoryHandler.List)
	api.GET("/categories/:id", categoryHandler.Get)
	api.GET("/authors", authorHandler.List)
	api.GET("/authors/:id", authorHandler.Get)
	api.POST("/auth/register", authHandler.Register)
	api.POST("/auth/login", authHandler.Login)

	// Catalog writes: public unless WithAuthForWrites(true).
	writes := api.Group("", catalogWriteGuard...)
	writes.POST("/books", bookHandler.Create)
	writes.PUT("/books/:id", bookHandler.Update)
	writes.DELETE("/books/:id", bookHandler.Delete)
	writes.POST("/books/:id/copies", copyHandler.Create)
	writes.POST("/categories", categoryHandler.Create)
	writes.POST("/authors", authorHandler.Create)

	// Any signed-in user.
	protected := api.Group("", authenticated)
	protected.GET("/me/loans", loanHandler.Mine)

	// Librarian or admin.
	staff := api.Group("", staffOnly...)
	staff.GET("/loans", loanHandler.List)
	staff.POST("/loans", loanHandler.Create)
	staff.POST("/loans/:id/return", loanHandler.Return)

	// Admin only.
	admin := api.Group("", authenticated, middleware.RequireRole(model.RoleAdmin))
	admin.GET("/users", userHandler.List)
	admin.PUT("/users/:id/role", userHandler.UpdateRole)

	web := webhandler.NewHandler(books,
		webhandler.WithAccounts(users),
		webhandler.WithEditorsOnly(o.requireAuthForWrites),
		webhandler.WithLoginLimiter(loginLimiter),
		webhandler.WithRegistrationLimiter(registrationLimiter),
	)
	registerWebRoutes(router, web)
	return router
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
