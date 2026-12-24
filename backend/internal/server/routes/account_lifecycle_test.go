package routes

import (
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAccountLifecycleRoutesRequireAdmin(t *testing.T) {
	router := gin.New()
	group := router.Group("/admin")
	group.Use(func(c *gin.Context) {
		if role := c.GetHeader("X-Test-Role"); role != "" {
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
	})
	registerAccountLifecycleRoutes(group, &handler.Handlers{Admin: &handler.AdminHandlers{AccountLifecycle: admin.NewAccountLifecycleHandler(nil)}})
	for _, route := range []struct{ method, path string }{{"GET", ""}, {"GET", "/2"}, {"GET", "/2/events"}, {"POST", "/sync"}, {"PATCH", "/2/profile"}} {
		// With no service bound, only an administrator reaches the handler's 503.
		for role, want := range map[string]int{"": 401, "observer": 403, "admin": 503} {
			req := httptest.NewRequest(route.method, "/admin/account-lifecycle"+route.path, nil)
			req.Header.Set("X-Test-Role", role)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, want, w.Code, route.path)
		}
	}
}
