package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/bcrypt"

	"edu.local/backend/internal/auth"
)

func authHTTPHandler(app *App) http.Handler {
	return app.Routes()
}

func authHTTPRequest(app *App, method string, path string, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for _, cookie := range cookies {
		if cookie != nil {
			r.AddCookie(cookie)
		}
	}
	w := httptest.NewRecorder()
	authHTTPHandler(app).ServeHTTP(w, r)
	return w
}

func authResponseCookie(t *testing.T, w *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	response := w.Result()
	defer response.Body.Close()
	for _, cookie := range response.Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatal("missing cookie:", name)
	return nil
}

func expectAuthLogin(t *testing.T, mock sqlmock.Sqlmock) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(testUserQuery).WithArgs(testEmail).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "password_hash"}).AddRow("1", string(hash)))
}

func checkAuthEmptyResponse(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected auth response: %d %s", w.Code, w.Body.String())
	}
	checkRequestID(t, w)
}

func TestRefreshHTTPAfterAccessExpiration(t *testing.T) {
	app, mock := newTestApp(t)
	now := time.Now().Add(-2 * time.Hour)
	app.Sessions = auth.NewSessions(func() time.Time { return now })
	old, err := app.Sessions.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	now = time.Now()
	w := authHTTPRequest(app, http.MethodGet, "/api/v1/me", "", &http.Cookie{Name: "edu_session", Value: old.AccessToken})
	checkAPIError(t, w, 401, "session_expired")
	if len(w.Header().Values("Set-Cookie")) != 0 {
		t.Fatal("a late 401 must not clear a newly rotated cookie")
	}

	w = authHTTPRequest(app, http.MethodPost, "/api/v1/auth/refresh", "", &http.Cookie{Name: "edu_refresh", Value: old.RefreshToken})
	checkAuthEmptyResponse(t, w, 200)
	access := authResponseCookie(t, w, "edu_session")
	refresh := authResponseCookie(t, w, "edu_refresh")
	if access.Value == old.AccessToken || refresh.Value == old.RefreshToken || len(w.Header().Values("Set-Cookie")) != 2 {
		t.Fatal("refresh must issue exactly two new cookies")
	}
	if !refresh.Expires.Equal(old.RefreshExpires.Truncate(time.Second)) {
		t.Fatal("refresh cookie must preserve the initial deadline")
	}
	w = authHTTPRequest(app, http.MethodPost, "/api/v1/auth/refresh", "", &http.Cookie{Name: "edu_refresh", Value: old.RefreshToken})
	checkAPIError(t, w, 401, "refresh_invalid")
	if len(w.Header().Values("Set-Cookie")) != 0 {
		t.Fatal("a rejected old refresh must not overwrite the successful response cookies")
	}
	expectCurrentUserEmail(mock, "7", testEmail)
	w = authHTTPRequest(app, http.MethodGet, "/api/v1/me", "", access)
	if w.Code != 200 {
		t.Fatal("new access cookie must authenticate")
	}
	var user struct {
		UserID string `json:"user_id"`
		Email  string `json:"email"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &user); err != nil || user.UserID != "7" || user.Email != testEmail {
		t.Fatal("refresh changed the session owner")
	}
}

func TestRefreshHTTPErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		code string
	}{
		{"missing", "refresh_invalid"},
		{"empty", "refresh_invalid"},
		{"unknown", "refresh_invalid"},
		{"access instead of refresh", "refresh_invalid"},
		{"expired", "refresh_expired"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, _ := newTestApp(t)
			now := time.Now()
			app.Sessions = auth.NewSessions(func() time.Time { return now })
			pair, err := app.Sessions.CreatePair("7")
			if err != nil {
				t.Fatal(err)
			}
			var cookies []*http.Cookie
			switch test.name {
			case "empty":
				cookies = append(cookies, &http.Cookie{Name: "edu_refresh"})
			case "unknown":
				cookies = append(cookies, &http.Cookie{Name: "edu_refresh", Value: "unknown"})
			case "access instead of refresh":
				cookies = append(cookies, &http.Cookie{Name: "edu_refresh", Value: pair.AccessToken})
			case "expired":
				now = now.Add(8 * 24 * time.Hour)
				cookies = append(cookies, &http.Cookie{Name: "edu_refresh", Value: pair.RefreshToken})
			}
			w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/refresh", "", cookies...)
			checkAPIError(t, w, 401, test.code)
			checkAPIErrorField(t, w, "")
			if len(w.Header().Values("Set-Cookie")) != 0 {
				t.Fatal("failed refresh must not modify cookies")
			}
			if test.name == "expired" {
				if _, ok := app.Sessions.Lookup(pair.AccessToken); ok {
					t.Fatal("expired pair was not revoked")
				}
			}
		})
	}
}

func TestLoginReplacesPreviousPair(t *testing.T) {
	app, mock := newTestApp(t)
	old, err := app.Sessions.CreatePair("1")
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.Sessions.CreatePair("1")
	if err != nil {
		t.Fatal(err)
	}
	expectAuthLogin(t, mock)
	w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/login",
		`{"email":"learner-a@example.invalid","password":"training-password-123"}`,
		&http.Cookie{Name: "edu_session", Value: old.AccessToken},
		&http.Cookie{Name: "edu_refresh", Value: old.RefreshToken})
	checkAuthEmptyResponse(t, w, 200)
	access := authResponseCookie(t, w, "edu_session")
	refresh := authResponseCookie(t, w, "edu_refresh")
	if access.Value == old.AccessToken || refresh.Value == old.RefreshToken {
		t.Fatal("login must replace the old pair")
	}
	if _, ok := app.Sessions.Lookup(old.AccessToken); ok {
		t.Fatal("old access was not revoked")
	}
	if _, err := app.Sessions.RotatePair(old.RefreshToken); !errors.Is(err, auth.ErrRefreshInvalid) {
		t.Fatal("old refresh was not revoked")
	}
	checkStoredPair(t, app.Sessions, other, "1")
}

func TestPairCookieAttributesAndRemainingLifetime(t *testing.T) {
	pair := auth.TokenPair{AccessToken: "access", RefreshToken: "refresh",
		AccessExpires: time.Now().Add(time.Hour), RefreshExpires: time.Now().Add(2 * time.Hour)}
	w := httptest.NewRecorder()
	setPairCookies(w, pair)
	for _, test := range []struct {
		name     string
		path     string
		deadline time.Time
		maxAge   int
	}{
		{"edu_session", "/", pair.AccessExpires, 3600},
		{"edu_refresh", "/api/v1/auth", pair.RefreshExpires, 7200},
	} {
		cookie := authResponseCookie(t, w, test.name)
		if cookie.Path != test.path || cookie.Domain != "" || !cookie.HttpOnly || cookie.Secure ||
			cookie.SameSite != http.SameSiteLaxMode || !cookie.Expires.Equal(test.deadline.Truncate(time.Second)) ||
			cookie.MaxAge > test.maxAge || cookie.MaxAge < test.maxAge-1 {
			t.Fatal("incorrect cookie attributes or remaining lifetime:", test.name)
		}
	}
	w = httptest.NewRecorder()
	clearPairCookies(w)
	for _, test := range []struct {
		name string
		path string
	}{{"edu_session", "/"}, {"edu_refresh", "/api/v1/auth"}} {
		cookie := authResponseCookie(t, w, test.name)
		if cookie.Value != "" || cookie.MaxAge >= 0 || !cookie.Expires.Before(time.Now()) || cookie.Path != test.path {
			t.Fatal("cookie deletion must keep the original path:", test.name)
		}
	}
}

func TestLogoutWithOnlyRefresh(t *testing.T) {
	app, _ := newTestApp(t)
	pair, err := app.Sessions.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.Sessions.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions.Delete(pair.AccessToken)
	for attempt := 0; attempt < 2; attempt++ {
		w := authHTTPRequest(app, http.MethodPost, "/api/v1/auth/logout", "", &http.Cookie{Name: "edu_refresh", Value: pair.RefreshToken})
		checkAuthEmptyResponse(t, w, 204)
		if len(w.Header().Values("Set-Cookie")) != 2 {
			t.Fatal("logout must clear both cookies")
		}
		for _, name := range []string{"edu_session", "edu_refresh"} {
			if cookie := authResponseCookie(t, w, name); cookie.Value != "" || cookie.MaxAge >= 0 {
				t.Fatal("logout cookie was not cleared")
			}
		}
	}
	if _, err := app.Sessions.RotatePair(pair.RefreshToken); !errors.Is(err, auth.ErrRefreshInvalid) {
		t.Fatal("logout must revoke refresh")
	}
	checkStoredPair(t, app.Sessions, other, "7")
}

func TestAuthWithBrowserCookieJar(t *testing.T) {
	app, mock := newTestApp(t)
	expectAuthLogin(t, mock)
	server := httptest.NewServer(authHTTPHandler(app))
	defer server.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	client.Jar = jar
	client.Timeout = 5 * time.Second
	do := func(method string, path string, body string, status int) {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != status {
			t.Fatalf("%s: status=%d body=%s err=%v", path, response.StatusCode, data, err)
		}
	}
	do(http.MethodPost, "/api/v1/auth/login", `{"email":"learner-a@example.invalid","password":"training-password-123"}`, 200)
	meURL, _ := url.Parse(server.URL + "/api/v1/me")
	refreshURL, _ := url.Parse(server.URL + "/api/v1/auth/refresh")
	if cookies := jar.Cookies(meURL); len(cookies) != 1 || cookies[0].Name != "edu_session" {
		t.Fatal("refresh cookie must not be sent to ordinary API paths")
	}
	if len(jar.Cookies(refreshURL)) != 2 {
		t.Fatal("auth paths must receive both cookies")
	}
	oldAccess := jar.Cookies(meURL)[0].Value
	do(http.MethodPost, "/api/v1/auth/refresh", "", 200)
	if cookies := jar.Cookies(meURL); len(cookies) != 1 || cookies[0].Value == oldAccess {
		t.Fatal("browser jar did not save rotated cookies")
	}
	expectCurrentUserEmail(mock, "1", testEmail)
	do(http.MethodGet, "/api/v1/me", "", 200)
	do(http.MethodPost, "/api/v1/auth/logout", "", 204)
	if len(jar.Cookies(refreshURL)) != 0 {
		t.Fatal("logout did not remove both cookies from the browser jar")
	}
	do(http.MethodPost, "/api/v1/auth/refresh", "", 401)
}

func checkStoredPair(t *testing.T, sessions *auth.Sessions, pair auth.TokenPair, userID string) {
	t.Helper()
	if got, err := sessions.LookupWithError(pair.AccessToken); err != nil || got != userID {
		t.Fatal("independent pair must keep authenticating its owner")
	}
}
