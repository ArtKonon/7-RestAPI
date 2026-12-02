// Package app wires handlers, middleware and repositories into an http.Handler.
package app

import (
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
	"libratrack/internal/repository"
	"libratrack/swagger"
	webasset "libratrack/web"
)

// NewRouter returns the course-contract API (README, section 3) on a new, empty
// in-memory store, plus the HTML catalog on the same store. Every call has its own
// storage. The autotests use only this function.
func NewRouter() http.Handler {
	books := repository.NewInMemoryBookRepository()
	router := newBaseRouter()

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
	cookieSecret         string
}

// WithAuthForWrites requires a librarian or admin token for catalog writes (books,
// categories, authors, copies and the HTML forms). Without it these routes are
// public. cmd/api turns it on unless REQUIRE_AUTH_FOR_WRITES=false.
func WithAuthForWrites(enabled bool) Option {
	return func(o *options) { o.requireAuthForWrites = enabled }
}

// WithCookieSecret sets the key that signs the profile cookie of the HTML catalog.
func WithCookieSecret(secret string) Option {
	return func(o *options) { o.cookieSecret = secret }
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
	authHandler := handler.NewAuthHandler(users)
	userHandler := handler.NewUserHandler(users)
	loanHandler := handler.NewLoanHandler(repository.NewLoanRepository(db))

	staffOnly := []gin.HandlerFunc{middleware.AuthMiddleware(), middleware.RequireRole(model.RoleLibrarian, model.RoleAdmin)}
	var catalogWriteGuard []gin.HandlerFunc
	if o.requireAuthForWrites {
		catalogWriteGuard = staffOnly
	}

	router := newBaseRouter()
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
	protected := api.Group("", middleware.AuthMiddleware())
	protected.GET("/me/loans", loanHandler.Mine)

	// Librarian or admin.
	staff := api.Group("", staffOnly...)
	staff.POST("/loans", loanHandler.Create)
	staff.POST("/loans/:id/return", loanHandler.Return)

	// Admin only.
	admin := api.Group("", middleware.AuthMiddleware(), middleware.RequireRole(model.RoleAdmin))
	admin.GET("/users", userHandler.List)
	admin.PUT("/users/:id/role", userHandler.UpdateRole)

	registerWebRoutes(router, webhandler.NewHandler(books, webhandler.WithCookieSecret(o.cookieSecret)), catalogWriteGuard...)
	return router
}

// newBaseRouter sets up middleware, JSON 404/405 answers, /health and Swagger.
func newBaseRouter() *gin.Engine {
	router := gin.New()
	router.HandleMethodNotAllowed = true
	router.Use(middleware.Logger(), middleware.Recovery(), middleware.CORS())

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

// mountSwagger serves the embedded Swagger UI at /swagger/index.html and the
// specification at /swagger/openapi.yaml.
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
		contentType := "text/html; charset=utf-8"
		if path.Ext(name) == ".yaml" {
			contentType = "application/yaml; charset=utf-8"
		}
		c.Data(http.StatusOK, contentType, data)
	})
}

// registerWebRoutes mounts the HTML catalog. writeGuard runs before the routes that
// change books or authors.
func registerWebRoutes(router *gin.Engine, h *webhandler.Handler, writeGuard ...gin.HandlerFunc) {
	router.GET("/", wrap(h.StartPage))
	router.GET("/clock", wrap(h.Clock))
	router.GET("/books", wrap(h.ListBooksPage))
	router.GET("/books/new", wrap(h.NewBookPage))
	router.GET("/books/:id/edit", wrap(h.EditBookPage))
	router.GET("/authors", wrap(h.AuthorsPage))
	router.GET("/authors/:name/edit", wrap(h.EditAuthorPage))
	router.GET("/login", wrap(h.LoginPage))
	router.POST("/login", wrap(h.SaveProfile))
	router.GET("/static/*filepath", gin.WrapH(http.StripPrefix("/static/", http.FileServer(http.FS(webasset.AssetFS)))))

	writes := router.Group("", writeGuard...)
	writes.POST("/books", wrap(h.CreateBook))
	writes.POST("/books/:id", wrap(h.UpdateBook))
	writes.DELETE("/books/:id", wrap(h.DeleteBook))
	writes.POST("/authors/:name", wrap(h.UpdateAuthor))
}

// wrap adapts a net/http handler to gin and copies the gin path parameters into
// r.PathValue, so the web handlers stay plain net/http code.
func wrap(fn http.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, param := range c.Params {
			c.Request.SetPathValue(param.Key, param.Value)
		}
		fn(c.Writer, c.Request)
	}
}
