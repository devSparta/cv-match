package httpapi

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

const registerUserQuery = `INSERT INTO users(email, password_hash) VALUES ($1, $2) ON CONFLICT (email) DO NOTHING`

type registerPasswordHashArg struct {
	password string
}

func (arg registerPasswordHashArg) Match(value driver.Value) bool {
	hash, ok := value.(string)
	if !ok || hash == arg.password {
		return false
	}
	cost, err := bcrypt.Cost([]byte(hash))
	return err == nil && cost == bcrypt.DefaultCost &&
		bcrypt.CompareHashAndPassword([]byte(hash), []byte(arg.password)) == nil
}

func registerRequest(app *App, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", body)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.Routes().ServeHTTP(w, r)
	return w
}

func registerBody(t *testing.T, email string, password string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestRegisterSuccess(t *testing.T) {
	for _, password := range []string{"password", strings.Repeat("a", 72), strings.Repeat("я", 36)} {
		t.Run(password, func(t *testing.T) {
			app, mock := newTestApp(t)
			mock.ExpectExec(registerUserQuery).
				WithArgs(testEmail, registerPasswordHashArg{password}).
				WillReturnResult(sqlmock.NewResult(0, 1))
			w := registerRequest(app, strings.NewReader(registerBody(t, "  "+testEmail+"  ", password)))
			if w.Code != http.StatusCreated || w.Body.Len() != 0 ||
				w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" {
				t.Fatalf("unexpected registration response: %d %v %s", w.Code, w.Header(), w.Body.String())
			}
			checkRequestID(t, w)
		})
	}
}

func TestRegisterValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		body   string
		status int
		code   string
		field  string
	}{
		{"invalid JSON", "{", 400, "invalid_json", ""},
		{"trailing object", `{"email":"learner-a@example.invalid","password":"password"}{}`, 400, "invalid_json", ""},
		{"wrong password JSON type", `{"email":"learner-a@example.invalid","password":123}`, 400, "invalid_json", ""},
		{"missing email", `{"password":"password"}`, 400, "bad_request", "email"},
		{"invalid email", registerBody(t, "invalid", "password"), 400, "bad_request", "email"},
		{"display name", registerBody(t, "Learner <learner-a@example.invalid>", "password"), 400, "bad_request", "email"},
		{"angle brackets", registerBody(t, "<learner-a@example.invalid>", "password"), 400, "bad_request", "email"},
		{"short password", registerBody(t, testEmail, "1234567"), 400, "bad_request", "password"},
		{"missing password", `{"email":"learner-a@example.invalid"}`, 400, "bad_request", "password"},
		{"73 bytes", registerBody(t, testEmail, strings.Repeat("a", 73)), 400, "bad_request", "password"},
		{"74 Unicode bytes", registerBody(t, testEmail, strings.Repeat("я", 37)), 400, "bad_request", "password"},
		{"body above limit", strings.Repeat("x", maxRegisterBody+1), 413, "body_too_large", ""},
		{"body far above limit", strings.Repeat("x", maxRegisterBody*2), 413, "body_too_large", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, _ := newTestApp(t)
			w := registerRequest(app, strings.NewReader(test.body))
			checkAPIError(t, w, test.status, test.code)
			checkAPIErrorField(t, w, test.field)
		})
	}
}

type registerReadCloser struct {
	io.Reader
	closed bool
}

func (body *registerReadCloser) Close() error {
	body.closed = true
	return nil
}

func TestRegisterReadErrorClosesBody(t *testing.T) {
	app, _ := newTestApp(t)
	body := &registerReadCloser{Reader: iotest.ErrReader(errors.New("input failed"))}
	w := registerRequest(app, body)
	checkAPIError(t, w, 400, "invalid_body")
	checkAPIErrorField(t, w, "")
	if !body.closed {
		t.Fatal("request body was not closed")
	}
}

func TestRegisterBodyAtLimit(t *testing.T) {
	app, mock := newTestApp(t)
	body := `{"email":"learner-a@example.invalid","password":"password","padding":"` +
		strings.Repeat("a", maxRegisterBody-len(`{"email":"learner-a@example.invalid","password":"password","padding":""}`)) + `"}`
	if len(body) != maxRegisterBody {
		t.Fatal("incorrect boundary test body")
	}
	mock.ExpectExec(registerUserQuery).WithArgs(testEmail, registerPasswordHashArg{"password"}).
		WillReturnResult(sqlmock.NewResult(0, 1))
	w := registerRequest(app, strings.NewReader(body))
	if w.Code != http.StatusCreated {
		t.Fatalf("exact body limit rejected: %d %s", w.Code, w.Body.String())
	}
}

func TestRegisterDatabaseErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		result driver.Result
		err    error
		status int
		code   string
		field  string
	}{
		{"email exists", sqlmock.NewResult(0, 0), nil, 409, "email_exists", "email"},
		{"database failed", nil, errors.New("database unavailable"), 500, "internal_error", ""},
		{"unrelated unique violation", nil, &pgconn.PgError{Code: "23505", ConstraintName: "users_pkey", Detail: "private email"}, 500, "internal_error", ""},
		{"rows affected failed", sqlmock.NewErrorResult(errors.New("rows failed")), nil, 500, "internal_error", ""},
		{"unexpected row count", sqlmock.NewResult(0, 2), nil, 500, "internal_error", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			expectation := mock.ExpectExec(registerUserQuery).
				WithArgs(testEmail, registerPasswordHashArg{"password"})
			if test.err != nil {
				expectation.WillReturnError(test.err)
			} else {
				expectation.WillReturnResult(test.result)
			}
			w := registerRequest(app, strings.NewReader(registerBody(t, testEmail, "password")))
			checkAPIError(t, w, test.status, test.code)
			checkAPIErrorField(t, w, test.field)
			if strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "23505") {
				t.Fatal("database details leaked in the response")
			}
		})
	}
}
