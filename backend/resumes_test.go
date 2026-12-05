package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

const resumeInsertQuery = `INSERT INTO resumes (user_id, storage_name, status, expires_at)
	VALUES ($1, $2, $3, $4) RETURNING resume_id, status`

const resumeInfoQuery = `SELECT user_id, status, rejection_reason, expires_at
	FROM resumes WHERE resume_id = $1`

const resumeFileQuery = `SELECT user_id, storage_name, expires_at
	FROM resumes WHERE resume_id = $1`

const resumeOwnerQuery = `SELECT user_id, storage_name FROM resumes WHERE resume_id = $1`

const resumeUpdateQuery = `UPDATE resumes
	SET status = $1, extracted_text = $2, rejection_reason = $3
	WHERE resume_id = $4 AND expires_at > now() RETURNING resume_id`

const resumeDeleteQuery = `DELETE FROM resumes WHERE resume_id = $1 AND user_id = $2`

const resumeCleanupQuery = `SELECT resume_id, storage_name FROM resumes
	WHERE expires_at <= now() ORDER BY expires_at, resume_id LIMIT 100`

const resumeExpiredDeleteQuery = `DELETE FROM resumes WHERE resume_id = $1 AND expires_at <= now()`

type uploadPathArg struct {
	dir  string
	path *string
}

func (arg uploadPathArg) Match(value driver.Value) bool {
	path, ok := value.(string)
	if !ok || filepath.Dir(path) != arg.dir || filepath.Base(path) == "client.pdf" {
		return false
	}

	if arg.path != nil {
		*arg.path = path
	}

	return true
}

type resumeExpiryArg struct {
	started time.Time
}

func (arg resumeExpiryArg) Match(value driver.Value) bool {
	expires, ok := value.(time.Time)
	return ok && !expires.Before(arg.started.Add(2*time.Hour)) &&
		!expires.After(time.Now().Add(2*time.Hour))
}

func resumeRequest(t *testing.T, app *App, method string, path string, body io.Reader, contentType string, userId string) *httptest.ResponseRecorder {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/resumes", app.uploadResume)
	mux.HandleFunc("GET /api/v1/resumes/{resume_id}", app.getResume)
	mux.HandleFunc("POST /api/v1/resumes/{resume_id}/parse", app.parseResume)
	mux.HandleFunc("GET /api/v1/resumes/{resume_id}/file", app.downloadResume)
	mux.HandleFunc("DELETE /api/v1/resumes/{resume_id}", app.deleteResume)

	r := httptest.NewRequest(method, path, body)
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}

	if userId != "" {
		token, err := app.Sessions.Create(userId, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: "edu_session", Value: token})
	}

	w := httptest.NewRecorder()
	withRequestID(mux).ServeHTTP(w, r)
	checkRequestID(t, w)
	return w
}

func resumeForm(t *testing.T, field string, content string, extra bool) ([]byte, string) {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	if field != "" {
		part, err := writer.CreateFormFile(field, "client.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(part, content); err != nil {
			t.Fatal(err)
		}
	}

	if extra {
		if err := writer.WriteField("extra", "unexpected"); err != nil {
			t.Fatal(err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	return body.Bytes(), writer.FormDataContentType()
}

func assertNoResumeFiles(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("unfinished files left: %v, %v", entries, err)
	}
}

func TestResumeLifecycle(t *testing.T) {
	app, mock := newTestApp(t)
	app.UploadDir = t.TempDir()

	content := "  Учебное резюме: Go developer\n"
	var storedPath string

	mock.ExpectQuery(resumeInsertQuery).
		WithArgs("1", uploadPathArg{app.UploadDir, &storedPath},
			"accepted", resumeExpiryArg{time.Now()}).
		WillReturnRows(sqlmock.NewRows([]string{"resume_id", "status"}).
			AddRow("1", "accepted"))

	body, contentType := resumeForm(t, "file", content, false)
	w := resumeRequest(t, app, "POST", "/api/v1/resumes",
		bytes.NewReader(body), contentType, "1")

	if w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}

	var uploaded map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	if uploaded["resume_id"] != "1" || uploaded["status"] != "accepted" {
		t.Fatal(uploaded)
	}

	stored, err := os.ReadFile(storedPath)
	if err != nil || string(stored) != content {
		t.Fatalf("stored content differs: %v", err)
	}

	expires := time.Now().Add(resumeTTL)
	mock.ExpectQuery(resumeInfoQuery).WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{
			"user_id", "status", "rejection_reason", "expires_at",
		}).AddRow("1", "accepted", nil, expires))

	w = resumeRequest(t, app, "GET", "/api/v1/resumes/1", nil, "", "1")

	var info map[string]any
	if err = json.Unmarshal(w.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || info["status"] != "accepted" ||
		info["rejection_reason"] != "" {
		t.Fatal(w.Code, info)
	}
	if info["storage_name"] != nil || info["user_id"] != nil {
		t.Fatal("private fields leaked")
	}

	mock.ExpectQuery(resumeFileQuery).WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{
			"user_id", "storage_name", "expires_at",
		}).AddRow("1", storedPath, expires))

	mock.ExpectQuery(resumeUpdateQuery).
		WithArgs("parsed", strings.TrimSpace(content), nil, int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"resume_id"}).AddRow("1"))

	w = resumeRequest(t, app, "POST", "/api/v1/resumes/1/parse", nil, "", "1")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"parsed"`) {
		t.Fatalf("parse: %d %s", w.Code, w.Body.String())
	}

	for _, method := range []string{"GET", "HEAD"} {
		mock.ExpectQuery(resumeFileQuery).WithArgs(int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{
				"user_id", "storage_name", "expires_at",
			}).AddRow("1", storedPath, expires))

		w = resumeRequest(t, app, method, "/api/v1/resumes/1/file", nil, "", "1")

		if w.Code != 200 ||
			w.Header().Get("Content-Type") != "application/octet-stream" ||
			w.Header().Get("Content-Length") != strconv.Itoa(len(content)) ||
			w.Header().Get("Content-Disposition") != `attachment; filename="resume.txt"` ||
			w.Header().Get("Cache-Control") != "no-store" ||
			w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal(method, w.Code, w.Header())
		}

		if method == "GET" && w.Body.String() != content ||
			method == "HEAD" && w.Body.Len() != 0 {
			t.Fatal("incorrect download body")
		}
	}

	mock.ExpectQuery(resumeOwnerQuery).WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "storage_name"}).
			AddRow("1", storedPath))

	mock.ExpectExec(resumeDeleteQuery).WithArgs(int64(1), "1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	w = resumeRequest(t, app, "DELETE", "/api/v1/resumes/1", nil, "", "1")
	if w.Code != 204 || w.Body.Len() != 0 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}

	assertNoResumeFiles(t, app.UploadDir)
}

func TestUploadErrors(t *testing.T) {
	for _, test := range []struct {
		name      string
		field     string
		content   string
		extra     bool
		truncated bool
		dbFailure bool
		want      int
		code      string
	}{
		{name: "missing file", want: 400, code: "bad_request"},
		{name: "wrong field", field: "other", content: "resume", want: 400, code: "bad_request"},
		{name: "empty file", field: "file", want: 422, code: "unprocessable_entity"},
		{name: "binary content", field: "file", content: "\x00\x01\x00", want: 415, code: "unsupported_media_type"},
		{name: "extra part", field: "file", content: "resume", extra: true, want: 400, code: "bad_request"},
		{name: "oversize", field: "file", content: strings.Repeat("a", maxResumeSize+1), want: 413, code: "payload_too_large"},
		{name: "truncated body", field: "file", content: strings.Repeat("a", 10000), truncated: true, want: 400, code: "bad_request"},
		{name: "database failure", field: "file", content: "resume", dbFailure: true, want: 500, code: "internal_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			app.UploadDir = t.TempDir()

			if test.dbFailure {
				mock.ExpectQuery(resumeInsertQuery).
					WillReturnError(errors.New("database unavailable"))
			}

			body, contentType := resumeForm(t, test.field, test.content, test.extra)
			if test.truncated {
				body = body[:len(body)-10]
			}

			w := resumeRequest(t, app, "POST", "/api/v1/resumes",
				bytes.NewReader(body), contentType, "1")

			checkAPIError(t, w, test.want, test.code)
			field := "file"
			if test.dbFailure {
				field = ""
			}
			checkAPIErrorField(t, w, field)
			assertNoResumeFiles(t, app.UploadDir)
		})
	}
}

func TestUploadMaximumSize(t *testing.T) {
	app, mock := newTestApp(t)
	app.UploadDir = t.TempDir()

	var storedPath string
	mock.ExpectQuery(resumeInsertQuery).
		WithArgs("1", uploadPathArg{app.UploadDir, &storedPath},
			"accepted", resumeExpiryArg{time.Now()}).
		WillReturnRows(sqlmock.NewRows([]string{"resume_id", "status"}).
			AddRow("1", "accepted"))

	body, contentType := resumeForm(t, "file",
		strings.Repeat("a", maxResumeSize), false)

	w := resumeRequest(t, app, "POST", "/api/v1/resumes",
		bytes.NewReader(body), contentType, "1")

	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}

	info, err := os.Stat(storedPath)
	if err != nil || info.Size() != maxResumeSize {
		t.Fatalf("incorrect stored size: %v", err)
	}

	if err = os.Remove(storedPath); err != nil {
		t.Fatal("file was not closed:", err)
	}
}

func TestResumeAccess(t *testing.T) {
	for _, operation := range []struct {
		method string
		path   string
		query  string
	}{
		{"GET", "/api/v1/resumes/1", resumeInfoQuery},
		{"POST", "/api/v1/resumes/1/parse", resumeFileQuery},
		{"GET", "/api/v1/resumes/1/file", resumeFileQuery},
		{"DELETE", "/api/v1/resumes/1", resumeOwnerQuery},
	} {
		for _, test := range []struct {
			name string
			user string
			want int
			code string
		}{
			{"no session", "", 401, "unauthorized"},
			{"invalid id", "1", 400, "bad_request"},
			{"missing record", "1", 404, "not_found"},
			{"other owner", "2", 403, "forbidden"},
			{"database failure", "1", 500, "internal_error"},
			{"expired", "1", 410, "resume_expired"},
		} {
			if operation.method == "DELETE" && test.name == "expired" {
				continue
			}

			t.Run(operation.method+operation.path+"/"+test.name, func(t *testing.T) {
				app, mock := newTestApp(t)
				path := operation.path

				if test.want == 400 {
					path = strings.Replace(path, "/1", "/abc", 1)
				} else if test.user != "" {
					q := mock.ExpectQuery(operation.query).WithArgs(int64(1))

					switch test.want {
					case 404:
						q.WillReturnError(sql.ErrNoRows)

					case 500:
						q.WillReturnError(errors.New("database unavailable"))

					default:
						expires := time.Now().Add(-time.Hour)

						if operation.query == resumeInfoQuery {
							q.WillReturnRows(sqlmock.NewRows([]string{
								"user_id", "status", "rejection_reason", "expires_at",
							}).AddRow("1", "accepted", nil, expires))
						} else if operation.query == resumeOwnerQuery {
							q.WillReturnRows(sqlmock.NewRows([]string{
								"user_id", "storage_name",
							}).AddRow("1", "unused"))
						} else {
							q.WillReturnRows(sqlmock.NewRows([]string{
								"user_id", "storage_name", "expires_at",
							}).AddRow("1", "unused", expires))
						}
					}
				}

				w := resumeRequest(t, app, operation.method, path, nil, "", test.user)
				checkAPIError(t, w, test.want, test.code)
				field := ""
				if test.want == http.StatusBadRequest {
					field = "resume_id"
				}
				checkAPIErrorField(t, w, field)
			})
		}
	}

	app, _ := newTestApp(t)
	w := resumeRequest(t, app, "POST", "/api/v1/resumes", nil, "", "")
	checkAPIError(t, w, 401, "unauthorized")
	checkAPIErrorField(t, w, "")
}

func TestParseRejectedContent(t *testing.T) {
	for _, test := range []struct {
		name    string
		content string
		want    int
		code    string
	}{
		{"spaces", " \t\r\n", 422, "unprocessable_entity"},
		{"BOM only", "\uFEFF", 422, "unprocessable_entity"},
		{"invalid UTF8", string([]byte{0xff}), 422, "unprocessable_entity"},
		{"NUL after prefix", strings.Repeat("a", 512) + "\x00", 422, "unprocessable_entity"},
		{"oversize storage file", strings.Repeat("a", maxResumeSize+1), 413, "payload_too_large"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			path := filepath.Join(t.TempDir(), "resume.txt")

			if err := os.WriteFile(path, []byte(test.content), 0600); err != nil {
				t.Fatal(err)
			}

			mock.ExpectQuery(resumeFileQuery).WithArgs(int64(1)).
				WillReturnRows(sqlmock.NewRows([]string{
					"user_id", "storage_name", "expires_at",
				}).AddRow("1", path, time.Now().Add(time.Hour)))

			mock.ExpectQuery(resumeUpdateQuery).
				WithArgs("rejected", nil, sqlmock.AnyArg(), int64(1)).
				WillReturnRows(sqlmock.NewRows([]string{"resume_id"}).AddRow("1"))

			w := resumeRequest(t, app, "POST", "/api/v1/resumes/1/parse", nil, "", "1")
			checkAPIError(t, w, test.want, test.code)

			if err := os.Remove(path); err != nil {
				t.Fatal("file was removed or not closed:", err)
			}
		})
	}
}

func TestParseExpiredDuringRead(t *testing.T) {
	app, mock := newTestApp(t)
	path := filepath.Join(t.TempDir(), "resume.txt")

	if err := os.WriteFile(path, []byte("valid resume"), 0600); err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(resumeFileQuery).WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{
			"user_id", "storage_name", "expires_at",
		}).AddRow("1", path, time.Now().Add(time.Hour)))

	mock.ExpectQuery(resumeUpdateQuery).
		WithArgs("parsed", "valid resume", nil, int64(1)).
		WillReturnError(sql.ErrNoRows)

	w := resumeRequest(t, app, "POST", "/api/v1/resumes/1/parse", nil, "", "1")
	checkAPIError(t, w, 410, "resume_unavailable")
}

func TestDeleteRetryAfterDatabaseFailure(t *testing.T) {
	app, mock := newTestApp(t)
	path := filepath.Join(t.TempDir(), "resume.txt")

	if err := os.WriteFile(path, []byte("training resume"), 0600); err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		mock.ExpectQuery(resumeOwnerQuery).WithArgs(int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"user_id", "storage_name"}).
				AddRow("1", path))

		q := mock.ExpectExec(resumeDeleteQuery).WithArgs(int64(1), "1")
		if attempt == 0 {
			q.WillReturnError(errors.New("database unavailable"))
		} else {
			q.WillReturnResult(sqlmock.NewResult(0, 1))
		}

		w := resumeRequest(t, app, "DELETE", "/api/v1/resumes/1", nil, "", "1")
		if attempt == 0 {
			checkAPIError(t, w, 500, "internal_error")
		} else if w.Code != 204 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}

		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("file was not deleted", err)
		}
	}
}

func TestCleanupExpiredResumes(t *testing.T) {
	app, mock := newTestApp(t)
	app.DB.SetMaxOpenConns(1)

	dir := t.TempDir()
	path := filepath.Join(dir, "expired.txt")
	missing := filepath.Join(dir, "already-removed.txt")

	if err := os.WriteFile(path, []byte("training resume"), 0600); err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(resumeCleanupQuery).
		WillReturnRows(sqlmock.NewRows([]string{"resume_id", "storage_name"}).
			AddRow(1, path).
			AddRow(2, missing)).
		RowsWillBeClosed()

	mock.ExpectExec(resumeExpiredDeleteQuery).WithArgs(int64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectExec(resumeExpiredDeleteQuery).WithArgs(int64(2)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := app.cleanupExpiredResumes(ctx); err != nil {
		t.Fatal(err)
	}

	assertNoResumeFiles(t, dir)
}

func TestCleanupContinuesAfterErrors(t *testing.T) {
	app, mock := newTestApp(t)
	dir := t.TempDir()
	blocked := filepath.Join(dir, "nonempty")

	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocked, "child"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	dbFailure := errors.New("database unavailable")

	mock.ExpectQuery(resumeCleanupQuery).
		WillReturnRows(sqlmock.NewRows([]string{"resume_id", "storage_name"}).
			AddRow(1, blocked).
			AddRow(2, filepath.Join(dir, "missing2")).
			AddRow(3, filepath.Join(dir, "missing3"))).
		RowsWillBeClosed()

	mock.ExpectExec(resumeExpiredDeleteQuery).WithArgs(int64(2)).
		WillReturnError(dbFailure)

	mock.ExpectExec(resumeExpiredDeleteQuery).WithArgs(int64(3)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := app.cleanupExpiredResumes(context.Background()); !errors.Is(err, dbFailure) {
		t.Fatal("cleanup errors were lost:", err)
	}

	if _, err := os.Stat(blocked); err != nil {
		t.Fatal("failed file must be retained for retry:", err)
	}
}

func TestCleanupReadError(t *testing.T) {
	app, mock := newTestApp(t)
	readErr := errors.New("rows unavailable")

	mock.ExpectQuery(resumeCleanupQuery).
		WillReturnRows(sqlmock.NewRows([]string{"resume_id", "storage_name"}).
			AddRow(1, "unused").
			RowError(0, readErr)).
		RowsWillBeClosed()

	if err := app.cleanupExpiredResumes(context.Background()); !errors.Is(err, readErr) {
		t.Fatal(err)
	}
}

func TestCleanupCanceled(t *testing.T) {
	app, _ := newTestApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := app.cleanupExpiredResumes(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		app.runResumeCleanup(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cleanup worker did not stop")
	}
}
