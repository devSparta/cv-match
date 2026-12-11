package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/bcrypt"

	"edu.local/backend/internal/analysis"
	"edu.local/backend/internal/auth"
	"edu.local/backend/internal/document"
)

const testEmail = "learner-a@example.invalid"
const testPassword = "training-password-123"
const testUserQuery = "SELECT user_id, password_hash FROM users WHERE email = $1"
const currentUserEmailQuery = "SELECT email FROM users WHERE user_id = $1"

func expectCurrentUserEmail(mock sqlmock.Sqlmock, userID string, email string) {
	mock.ExpectQuery(currentUserEmailQuery).WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow(email))
}

func newTestApp(t *testing.T) (*App, sqlmock.Sqlmock) {
	t.Helper()

	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		db.Close()
	})

	return &App{
		DB:           db,
		Extractor:    document.NewExtractor(),
		Analysis:     &analysis.Service{DB: db},
		Sessions:     auth.NewSessions(time.Now),
		LoginLimiter: auth.NewLoginLimiter(5, time.Minute),
	}, mock
}

func makeTestRequest(handler http.HandlerFunc, method string, path string, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}

	w := httptest.NewRecorder()
	withRequestID(handler).ServeHTTP(w, req)

	return w
}

func getSessionCookie(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()

	resp := w.Result()
	defer resp.Body.Close()

	for _, cookie := range resp.Cookies() {
		if cookie.Name == "edu_session" {
			return cookie
		}
	}

	t.Fatal("session cookie missing")
	return nil
}

func checkAPIError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	checkPublicResponse(t, w.Body.Bytes(), "ErrorResponse")

	if w.Code != status {
		t.Fatalf("status: got %d, want %d", w.Code, status)
	}
	if w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatal("error response must be JSON")
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("error response must not be cached")
	}

	var body struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("unexpected error code or empty message: %s", body.Error.Code)
	}
	if body.Error.RequestID != checkRequestID(t, w) {
		t.Fatal("error request_id must match X-Request-ID")
	}
}

func checkAPIErrorField(t *testing.T, w *httptest.ResponseRecorder, expected string) {
	t.Helper()

	var body struct {
		Error map[string]json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	value, exists := body.Error["field"]
	if expected == "" {
		if exists {
			t.Fatal("field must be omitted for a general error")
		}
		return
	}
	if !exists {
		t.Fatal("error field is missing")
	}

	var field string
	if err := json.Unmarshal(value, &field); err != nil {
		t.Fatal(err)
	}
	if field != expected {
		t.Fatalf("field: got %q, want %q", field, expected)
	}
}

func TestAuthLifecycle(t *testing.T) {
	app, mock := newTestApp(t)

	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(testUserQuery).
		WithArgs(testEmail).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "password_hash"}).
			AddRow("1", string(hash)))

	started := time.Now()
	w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/login",
		`{"email":"learner-a@example.invalid","password":"training-password-123"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("login status: got %d", w.Code)
	}
	checkRequestID(t, w)

	cookie := getSessionCookie(t, w)
	if cookie.Value == "" || cookie.MaxAge != 3600 {
		t.Fatal("token missing or cookie lifetime is not one hour")
	}
	if cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatal("unexpected session cookie attributes")
	}

	if cookie.Expires.Before(started.Add(time.Hour).Truncate(time.Second)) ||
		cookie.Expires.After(time.Now().Add(time.Hour)) {
		t.Fatal("session lifetime is not one hour")
	}

	expectCurrentUserEmail(mock, "1", testEmail)
	w = authHTTPRequest(app, http.MethodGet, "/api/v1/me", "", cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("me status: got %d", w.Code)
	}
	checkRequestID(t, w)
	checkPublicResponse(t, w.Body.Bytes(), "CurrentUser")
	var user struct {
		UserID string `json:"user_id"`
		Email  string `json:"email"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if user.UserID != "1" || user.Email != testEmail {
		t.Fatal("wrong current user")
	}

	w = authHTTPRequest(app, http.MethodPost, "/api/v1/auth/logout", "", cookie)
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatal("logout must return 204 with an empty body")
	}
	checkRequestID(t, w)
	cleared := getSessionCookie(t, w)
	if cleared.Value != "" || cleared.MaxAge >= 0 || cleared.Path != cookie.Path {
		t.Fatal("session cookie was not cleared")
	}
	if _, ok := app.Sessions.Lookup(cookie.Value); ok {
		t.Fatal("logged-out token is still active")
	}

	w = authHTTPRequest(app, http.MethodGet, "/api/v1/me", "", cookie)
	checkAPIError(t, w, http.StatusUnauthorized, "unauthorized")
}

func TestCurrentUserLookupFailure(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			app, mock := newTestApp(t)
			token, err := app.Sessions.Create("7", time.Hour)
			if err != nil {
				t.Fatal(err)
			}

			lookup := mock.ExpectQuery(currentUserEmailQuery).WithArgs("7")
			code := "internal_error"
			if status == http.StatusUnauthorized {
				lookup.WillReturnRows(sqlmock.NewRows([]string{"email"}))
				code = "unauthorized"
			} else {
				lookup.WillReturnError(errors.New("database unavailable"))
			}

			cookie := &http.Cookie{Name: "edu_session", Value: token}
			w := authHTTPRequest(app, http.MethodGet, "/api/v1/me", "", cookie)
			checkAPIError(t, w, status, code)
		})
	}
}

func TestLoginErrors(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		body        string
		queryResult string
		wantStatus  int
		wantCode    string
	}{
		{
			name:       "invalid JSON",
			body:       "{",
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "missing email",
			body:       `{"password":"training-password-123"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_credentials",
		},
		{
			name:       "missing password",
			body:       `{"email":"learner-a@example.invalid"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_credentials",
		},
		{
			name:       "body too large",
			body:       strings.Repeat("x", maxBody+1),
			wantStatus: http.StatusRequestEntityTooLarge,
			wantCode:   "body_too_large",
		},
		{
			name:        "wrong password",
			body:        `{"email":"learner-a@example.invalid","password":"wrong-password"}`,
			queryResult: "user",
			wantStatus:  http.StatusUnauthorized,
			wantCode:    "invalid_credentials",
		},
		{
			name:        "unknown user",
			body:        `{"email":"learner-a@example.invalid","password":"training-password-123"}`,
			queryResult: "empty",
			wantStatus:  http.StatusUnauthorized,
			wantCode:    "invalid_credentials",
		},
		{
			name:        "database error",
			body:        `{"email":"learner-a@example.invalid","password":"training-password-123"}`,
			queryResult: "error",
			wantStatus:  http.StatusInternalServerError,
			wantCode:    "internal_error",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)

			if test.queryResult != "" {
				query := mock.ExpectQuery(testUserQuery).WithArgs(testEmail)
				if test.queryResult == "error" {
					query.WillReturnError(errors.New("database unavailable"))
				} else {
					rows := sqlmock.NewRows([]string{"user_id", "password_hash"})
					if test.queryResult == "user" {
						rows.AddRow("1", string(hash))
					}
					query.WillReturnRows(rows)
				}
			}

			w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/login", test.body, nil)
			checkAPIError(t, w, test.wantStatus, test.wantCode)
			checkAPIErrorField(t, w, "")

			if w.Header().Get("Set-Cookie") != "" {
				t.Fatal("failed login must not issue a cookie")
			}
		})
	}
}

func TestMeUnauthorized(t *testing.T) {
	app := &App{
		Sessions: auth.NewSessions(time.Now),
	}
	expired, err := app.Sessions.Create("1", -time.Second)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		cookie   *http.Cookie
		wantCode string
	}{
		{
			name:     "missing cookie",
			wantCode: "unauthorized",
		},
		{
			name:     "empty token",
			cookie:   &http.Cookie{Name: "edu_session"},
			wantCode: "unauthorized",
		},
		{
			name:     "unknown token",
			cookie:   &http.Cookie{Name: "edu_session", Value: "unknown"},
			wantCode: "unauthorized",
		},
		{
			name:     "expired token",
			cookie:   &http.Cookie{Name: "edu_session", Value: expired},
			wantCode: "session_expired",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w := authHTTPRequest(app, http.MethodGet, "/api/v1/me", "", test.cookie)
			checkAPIError(t, w, http.StatusUnauthorized, test.wantCode)
			checkAPIErrorField(t, w, "")
		})
	}
}

func TestLogoutWithoutCookie(t *testing.T) {
	app := &App{
		Sessions: auth.NewSessions(time.Now),
	}

	for i := 0; i < 2; i++ {
		w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/logout", "", nil)
		if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
			t.Fatal("repeated logout must return 204 with an empty body")
		}
		checkRequestID(t, w)

		cookie := getSessionCookie(t, w)
		if cookie.Value != "" || cookie.MaxAge >= 0 {
			t.Fatal("logout must clear the cookie")
		}
	}
}

func TestLoginRateLimit(t *testing.T) {
	app, _ := newTestApp(t)

	for i := 0; i < 5; i++ {
		w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/login", "{}", nil)
		checkAPIError(t, w, http.StatusBadRequest, "invalid_credentials")
	}

	w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/login", "{}", nil)
	checkAPIError(t, w, http.StatusTooManyRequests, "rate_limited")
}

func TestLoginLimiterWindow(t *testing.T) {
	limiter := auth.NewLoginLimiter(2, time.Minute)
	now := time.Unix(1, 0)

	if !limiter.Allow("192.0.2.1", now) {
		t.Fatal("first attempt rejected")
	}
	if !limiter.Allow("192.0.2.1", now) {
		t.Fatal("second attempt rejected")
	}
	if limiter.Allow("192.0.2.1", now) {
		t.Fatal("limit was not enforced")
	}
	if !limiter.Allow("192.0.2.2", now) {
		t.Fatal("another IP must have its own limit")
	}
	if !limiter.Allow("192.0.2.1", now.Add(time.Minute)) {
		t.Fatal("limit did not reset")
	}
}

func TestRequireOwner(t *testing.T) {
	tests := []struct {
		name       string
		userID     string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "not authenticated",
			wantStatus: http.StatusUnauthorized,
			wantCode:   "unauthorized",
		},
		{
			name:       "another user",
			userID:     "2",
			wantStatus: http.StatusForbidden,
			wantCode:   "forbidden",
		},
		{
			name:       "owner",
			userID:     "1",
			wantStatus: http.StatusNoContent,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := &App{
				Sessions: auth.NewSessions(time.Now),
			}
			var cookie *http.Cookie
			if test.userID != "" {
				token, err := app.Sessions.Create(test.userID, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				cookie = &http.Cookie{Name: "edu_session", Value: token}
			}

			handler := func(w http.ResponseWriter, r *http.Request) {
				if !app.requireOwner(w, r, "1") {
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}

			w := makeTestRequest(app.withAuth(http.HandlerFunc(handler)).ServeHTTP, http.MethodGet, "/test-resource", "", cookie)
			if test.wantCode != "" {
				checkAPIError(t, w, test.wantStatus, test.wantCode)
			} else if w.Code != test.wantStatus {
				t.Fatalf("status: got %d, want %d", w.Code, test.wantStatus)
			}
			checkRequestID(t, w)
		})
	}
}

func TestLoginInvalidCredentialsSamePublicError(t *testing.T) {
	app, mock := newTestApp(t)
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	var previous struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Field   string `json:"field"`
	}
	previousID := ""
	for attempt := 0; attempt < 2; attempt++ {
		rows := sqlmock.NewRows([]string{"user_id", "password_hash"})
		if attempt == 0 {
			rows.AddRow("1", string(hash))
		}
		mock.ExpectQuery(testUserQuery).WithArgs(testEmail).WillReturnRows(rows)
		w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/login",
			`{"email":"learner-a@example.invalid","password":"wrong-password"}`, nil)
		checkAPIError(t, w, http.StatusUnauthorized, "invalid_credentials")
		checkAPIErrorField(t, w, "")

		var body struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Field   string `json:"field"`
			} `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		id := checkRequestID(t, w)
		if attempt == 0 {
			previous = body.Error
			previousID = id
		} else {
			if body.Error != previous {
				t.Fatal("wrong password and unknown user must have the same public error")
			}
			if id == previousID {
				t.Fatal("separate requests must have different request IDs")
			}
		}
	}
}
