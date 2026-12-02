package app_test

import (
	"testing"

	"gorm.io/gorm"

	"libratrack/internal/app"
)

// NewRouterWithDB registers every route once; gin panics on a duplicate route.
// It only stores the *gorm.DB, so a zero value is enough here.
func TestNewRouterWithDB_RegistersRoutesOnce(t *testing.T) {
	defer func() {
		if rec := recover(); rec != nil {
			t.Fatalf("NewRouterWithDB panicked while registering routes: %v", rec)
		}
	}()

	_ = app.NewRouterWithDB(&gorm.DB{})
	_ = app.NewRouterWithDB(&gorm.DB{}, app.WithAuthForWrites(true), app.WithCookieSecret("secret"))
}
