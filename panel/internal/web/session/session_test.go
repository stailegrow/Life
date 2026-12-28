package session

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

func TestSetLoginUserStoresOnlyUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(sessions.Sessions(sessionCookieName, cookie.NewStore([]byte("01234567890123456789012345678901"))))
	router.GET("/", func(c *gin.Context) {
		if err := SetLoginUser(c, &model.User{Id: 7, Username: "admin", Password: "hash"}); err != nil {
			t.Fatal(err)
		}
		got := sessions.Default(c).Get(loginUserKey)
		if got != 7 {
			t.Fatalf("stored session payload = %#v, want user id only", got)
		}
		c.Status(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestSessionUserIDSupportsLegacyUserPayload(t *testing.T) {
	id, ok := sessionUserID(model.User{Id: 11, Username: "admin", Password: "hash"})
	if !ok || id != 11 {
		t.Fatalf("legacy session payload resolved to (%d, %v), want (11, true)", id, ok)
	}
	id, ok = sessionUserID(&model.User{Id: 12, Username: "admin", Password: "hash"})
	if !ok || id != 12 {
		t.Fatalf("legacy pointer session payload resolved to (%d, %v), want (12, true)", id, ok)
	}
}

func TestLoginRotatesCSRFAndDropsAnonymousSessionValues(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(sessions.Sessions(sessionCookieName, cookie.NewStore([]byte("01234567890123456789012345678901"))))
	var old string
	r.GET("/anonymous", func(c *gin.Context) {
		sessions.Default(c).Set("anonymous", "state")
		var err error
		old, err = EnsureCSRFToken(c)
		if err != nil {
			t.Fatal(err)
		}
	})
	r.POST("/login", func(c *gin.Context) {
		if !ValidateCSRFToken(c) {
			t.Fatal("anonymous CSRF should be accepted before login")
		}
		if err := SetLoginUser(c, &model.User{Id: 7}); err != nil {
			t.Fatal(err)
		}
	})
	r.GET("/verify", func(c *gin.Context) {
		if ValidateCSRFToken(c) {
			t.Fatal("anonymous CSRF survived login")
		}
		if sessions.Default(c).Get("anonymous") != nil {
			t.Fatal("anonymous session state survived login")
		}
		if sessions.Default(c).Get(loginUserKey) != 7 {
			t.Fatal("authenticated user missing")
		}
		if token, err := EnsureCSRFToken(c); err != nil || token == old || token == "" {
			t.Fatal("new CSRF token missing")
		}
	})
	first := httptest.NewRecorder()
	r.ServeHTTP(first, httptest.NewRequest("GET", "/anonymous", nil))
	login := httptest.NewRequest("POST", "/login", nil)
	login.AddCookie(first.Result().Cookies()[0])
	login.Header.Set(CSRFHeaderName, old)
	logged := httptest.NewRecorder()
	r.ServeHTTP(logged, login)
	verify := httptest.NewRequest("GET", "/verify", nil)
	verify.AddCookie(logged.Result().Cookies()[0])
	verify.Header.Set(CSRFHeaderName, old)
	r.ServeHTTP(httptest.NewRecorder(), verify)
}
