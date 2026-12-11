package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"edu.local/backend/internal/auth"
)

type protectedRouteCase struct {
	method  string
	path    string
	handler http.HandlerFunc
}

func protectedRouteCases(app *App) []protectedRouteCase {
	return []protectedRouteCase{
		{http.MethodGet, "/api/v1/me", app.me},
		{http.MethodPost, "/api/v1/resumes", app.uploadResume},
		{http.MethodGet, "/api/v1/resumes/12", app.getResume},
		{http.MethodPost, "/api/v1/resumes/12/parse", app.parseResume},
		{http.MethodGet, "/api/v1/resumes/12/file", app.downloadResume},
		{http.MethodHead, "/api/v1/resumes/12/file", app.downloadResume},
		{http.MethodDelete, "/api/v1/resumes/12", app.deleteResume},
		{http.MethodPost, "/api/v1/analyses", app.startAnalysis},
		{http.MethodGet, "/api/v1/analyses/42", app.getAnalysisStatus},
	}
}

func TestUserIDFromContext(t *testing.T) {
	for _, test := range []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"missing", context.Background(), ""},
		{"stored", context.WithValue(context.Background(), userIDKey, "7"), "7"},
		{"empty", context.WithValue(context.Background(), userIDKey, ""), ""},
		{"wrong type", context.WithValue(context.Background(), userIDKey, 7), ""},
		{"ordinary string key", context.WithValue(context.Background(), "user_id", "7"), ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := userIDFromContext(test.ctx); got != test.want {
				t.Fatalf("user ID: got %q, want %q", got, test.want)
			}
		})
	}
}

func TestProtectedRoutesRequireSession(t *testing.T) {
	for _, mode := range []string{"missing", "expired"} {
		app, _ := newTestApp(t)
		for _, route := range protectedRouteCases(app) {
			t.Run(mode+" "+route.method+" "+route.path, func(t *testing.T) {
				var cookie *http.Cookie
				code := "unauthorized"
				if mode == "expired" {
					token, err := app.Sessions.Create("7", -time.Second)
					if err != nil {
						t.Fatal(err)
					}
					cookie = &http.Cookie{Name: "edu_session", Value: token}
					code = "session_expired"
				}
				w := authHTTPRequest(app, route.method, route.path, "{}", cookie)
				checkAPIError(t, w, http.StatusUnauthorized, code)
				checkAPIErrorField(t, w, "")
				if len(w.Header().Values("Set-Cookie")) != 0 {
					t.Fatal("authentication failure must not overwrite cookies")
				}
			})
		}
	}
}

func TestProtectedHandlersReadOnlyContext(t *testing.T) {
	app, _ := newTestApp(t)
	pair, err := app.Sessions.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range protectedRouteCases(app) {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			w := makeTestRequest(route.handler, route.method, route.path, "{}", &http.Cookie{Name: "edu_session", Value: pair.AccessToken})
			checkAPIError(t, w, http.StatusUnauthorized, "unauthorized")
		})
	}
}

func TestWithAuthContextAndSingleSessionCheck(t *testing.T) {
	app, mock := newTestApp(t)
	expectCurrentUserEmail(mock, "7", testEmail)
	pair, err := app.Sessions.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	key := ctxKey("existing-test-value")
	ctx = context.WithValue(ctx, key, "original")
	ctx = context.WithValue(ctx, userIDKey, "unverified")
	r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil).WithContext(ctx)
	r.Header.Set("X-User-ID", "999")
	r.AddCookie(&http.Cookie{Name: "edu_session", Value: pair.AccessToken})
	calls := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if userIDFromContext(r.Context()) != "7" || r.Context().Value(key) != "original" ||
			requestIDFromContext(r.Context()) != w.Header().Get("X-Request-ID") {
			t.Fatal("middleware must set the verified owner and preserve the parent context")
		}
		app.Sessions.Delete(pair.AccessToken)
		app.me(w, r)
		cancel()
		if r.Context().Err() != context.Canceled {
			t.Fatal("parent cancellation was lost")
		}
	})
	w := httptest.NewRecorder()
	withRequestID(app.withAuth(next)).ServeHTTP(w, r)
	if calls != 1 || w.Code != 200 {
		t.Fatalf("handler must use the context without rechecking the token: calls=%d status=%d", calls, w.Code)
	}
	var body struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.UserID != "7" {
		t.Fatal("wrong verified user in response")
	}
	if userIDFromContext(r.Context()) != "unverified" {
		t.Fatal("original request context was modified")
	}
	checkRequestID(t, w)
}

func TestPublicAuthRoutesWithoutAccess(t *testing.T) {
	for _, test := range []struct {
		path   string
		body   string
		status int
		code   string
	}{
		{"/api/v1/auth/register", "{", 400, "invalid_json"},
		{"/api/v1/auth/login", "{", 400, "invalid_json"},
		{"/api/v1/auth/refresh", "", 401, "refresh_invalid"},
		{"/api/v1/auth/logout", "", 204, ""},
	} {
		t.Run(test.path, func(t *testing.T) {
			app, _ := newTestApp(t)
			w := authHTTPRequest(app, http.MethodPost, test.path, test.body)
			if test.code != "" {
				checkAPIError(t, w, test.status, test.code)
			} else {
				checkAuthEmptyResponse(t, w, test.status)
			}
		})
	}
}

func TestHealthWithoutAccess(t *testing.T) {
	for _, ready := range []bool{true, false} {
		db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
		if err != nil {
			t.Fatal(err)
		}
		app := &App{DB: db, Sessions: auth.NewSessions(time.Now)}
		expectation := mock.ExpectPing()
		if !ready {
			expectation.WillReturnError(errors.New("database unavailable"))
		}
		w := authHTTPRequest(app, http.MethodGet, "/health", "")
		if ready {
			if w.Code != 200 || w.Body.String() != `{"status":"ok"}` {
				t.Fatalf("health must be public: %d %s", w.Code, w.Body.String())
			}
			checkRequestID(t, w)
		} else {
			checkAPIError(t, w, 503, "not_ready")
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		db.Close()
	}
}

func TestApplicationRoutingErrorsBeforeAuthentication(t *testing.T) {
	for _, test := range []struct {
		method string
		path   string
		status int
		code   string
		allow  string
	}{
		{http.MethodGet, "/api/v1/missing", 404, "not_found", ""},
		{http.MethodGet, "/api/v1/auth/login", 405, "method_not_allowed", "POST"},
		{http.MethodPost, "/api/v1/me", 405, "method_not_allowed", "GET, HEAD"},
		{http.MethodPut, "/api/v1/resumes/12/file", 405, "method_not_allowed", "GET, HEAD"},
		{http.MethodPost, "/health", 405, "method_not_allowed", "GET, HEAD"},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			app, _ := newTestApp(t)
			w := authHTTPRequest(app, test.method, test.path, "")
			checkAPIError(t, w, test.status, test.code)
			if w.Header().Get("Allow") != test.allow {
				t.Fatalf("unexpected Allow: %q", w.Header().Get("Allow"))
			}
		})
	}
}
