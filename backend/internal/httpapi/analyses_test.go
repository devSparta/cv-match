package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"

	"edu.local/backend/internal/analysis"
)

const startAnalysisResumeQuery = `SELECT user_id, status, extracted_text, rejection_reason, expires_at
	FROM resumes WHERE resume_id = $1`
const startAnalysisInsertQuery = `INSERT INTO analysis_jobs (user_id, resume_id, vacancy_text, vacancy_hash, request_id)
	VALUES ($1, $2, $3, $4, $5) ON CONFLICT ON CONSTRAINT analysis_jobs_request_unique DO NOTHING RETURNING job_id, status`
const startAnalysisExistingQuery = `SELECT job_id, status FROM analysis_jobs
	WHERE user_id = $1 AND resume_id = $2 AND vacancy_hash = $3`

type startRequestIDArg struct {
	value *string
}

func (arg startRequestIDArg) Match(value driver.Value) bool {
	id, ok := value.(string)
	if !ok || id == "" {
		return false
	}
	if arg.value != nil {
		*arg.value = id
	}
	return true
}

const analysisJobReadQuery = `SELECT job_id, user_id, resume_id, vacancy_text, vacancy_hash,
	status, result, score_source, error_code, error_message, error_field,
	request_id, created_at, started_at, finished_at
	FROM analysis_jobs WHERE job_id = $1`

var analysisJobReadColumns = []string{
	"job_id", "user_id", "resume_id", "vacancy_text", "vacancy_hash",
	"status", "result", "score_source", "error_code", "error_message", "error_field",
	"request_id", "created_at", "started_at", "finished_at",
}

func startAnalysisRequest(t *testing.T, app *App, body io.Reader, userID string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/analyses", body)
	r.Header.Set("Content-Type", "application/json")
	if userID != "" {
		token, err := app.Sessions.Create(userID, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: "edu_session", Value: token})
	}
	w := httptest.NewRecorder()
	app.Routes().ServeHTTP(w, r)
	checkRequestID(t, w)
	return w
}

func startAnalysisBody(t *testing.T, resumeID string, vacancy string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"resume_id": resumeID, "vacancy_text": vacancy,
		"user_id": "999", "request_id": "client-supplied",
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func startVacancyHash(vacancy string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(vacancy)))
	return hex.EncodeToString(sum[:])
}

func expectStartResume(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(startAnalysisResumeQuery).WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "status", "extracted_text", "rejection_reason", "expires_at"}).
			AddRow(int64(7), "parsed", "Учебное резюме", nil, time.Now().Add(time.Hour)))
}

func checkStartResponse(t *testing.T, w *httptest.ResponseRecorder, status int, jobStatus string) {
	t.Helper()
	checkPublicResponse(t, w.Body.Bytes(), "AnalysisSubmission")
	if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Location") != "/api/v1/analyses/42" {
		t.Fatalf("start response: %d %v %s", w.Code, w.Header(), w.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["job_id"] != "42" || body["status"] != jobStatus || body["status_url"] != "/api/v1/analyses/42" {
		t.Fatal("unexpected job response:", body)
	}
}

func TestStartAnalysisCreatesJob(t *testing.T) {
	app, mock := newTestApp(t)
	app.Analysis.Analyzer = panicAnalyzer{}
	vacancy := "Учебная вакансия"
	expectStartResume(mock)
	storedRequestID := ""
	mock.ExpectQuery(startAnalysisInsertQuery).
		WithArgs("7", int64(12), vacancy, startVacancyHash(vacancy), startRequestIDArg{&storedRequestID}).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "status"}).AddRow(int64(42), "queued"))
	w := startAnalysisRequest(t, app, bytes.NewReader(startAnalysisBody(t, "12", "  "+vacancy+"\n")), "7")
	checkStartResponse(t, w, http.StatusAccepted, "queued")
	if storedRequestID != checkRequestID(t, w) || storedRequestID == "client-supplied" {
		t.Fatal("job must store the server-generated request ID")
	}
}

func TestStartAnalysisReturnsExistingJob(t *testing.T) {
	for _, state := range []string{"queued", "running", "done", "failed"} {
		t.Run(state, func(t *testing.T) {
			app, mock := newTestApp(t)
			vacancy := "Учебная вакансия"
			previousRequestID := ""
			for attempt := 0; attempt < 2; attempt++ {
				expectStartResume(mock)
				storedRequestID := ""
				insert := mock.ExpectQuery(startAnalysisInsertQuery).
					WithArgs("7", int64(12), vacancy, startVacancyHash(vacancy), startRequestIDArg{&storedRequestID})
				if attempt == 0 {
					insert.WillReturnRows(sqlmock.NewRows([]string{"job_id", "status"}).AddRow("42", "queued"))
				} else {
					insert.WillReturnRows(sqlmock.NewRows([]string{"job_id", "status"}))
					mock.ExpectQuery(startAnalysisExistingQuery).WithArgs("7", int64(12), startVacancyHash(vacancy)).
						WillReturnRows(sqlmock.NewRows([]string{"job_id", "status"}).AddRow("42", state))
				}
				input := vacancy
				if attempt == 1 {
					input = " \t" + vacancy + "\n"
				}
				w := startAnalysisRequest(t, app, bytes.NewReader(startAnalysisBody(t, "12", input)), "7")
				responseStatus, responseState := http.StatusAccepted, "queued"
				if attempt == 1 {
					responseState = state
					if state == "done" || state == "failed" {
						responseStatus = http.StatusOK
					}
				}
				checkStartResponse(t, w, responseStatus, responseState)
				id := checkRequestID(t, w)
				if storedRequestID != id || id == previousRequestID {
					t.Fatal("each request needs a new request ID while the job ID stays the same")
				}
				previousRequestID = id
			}
		})
	}
}

func TestStartAnalysisInvalidRequest(t *testing.T) {
	for _, test := range []struct {
		name  string
		body  string
		want  int
		code  string
		field string
	}{
		{"invalid JSON", "{", 400, "invalid_json", ""},
		{"two JSON objects", `{"resume_id":"12","vacancy_text":"vacancy"}{}`, 400, "invalid_json", ""},
		{"wrong ID JSON type", `{"resume_id":12,"vacancy_text":"vacancy"}`, 400, "invalid_json", ""},
		{"missing ID", `{}`, 400, "bad_request", "resume_id"},
		{"invalid ID", `{"resume_id":"abc","vacancy_text":"vacancy"}`, 400, "bad_request", "resume_id"},
		{"zero ID", `{"resume_id":"0","vacancy_text":"vacancy"}`, 400, "bad_request", "resume_id"},
		{"negative ID", `{"resume_id":"-1","vacancy_text":"vacancy"}`, 400, "bad_request", "resume_id"},
		{"overflow ID", `{"resume_id":"9223372036854775808","vacancy_text":"vacancy"}`, 400, "bad_request", "resume_id"},
		{"missing vacancy", `{"resume_id":"12"}`, 422, "invalid_vacancy", "vacancy_text"},
		{"spaces vacancy", `{"resume_id":"12","vacancy_text":" \t\n"}`, 422, "invalid_vacancy", "vacancy_text"},
		{"body above limit", strings.Repeat("x", maxBody+1), 413, "body_too_large", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, _ := newTestApp(t)
			w := startAnalysisRequest(t, app, strings.NewReader(test.body), "7")
			checkAPIError(t, w, test.want, test.code)
			checkAPIErrorField(t, w, test.field)
		})
	}
}

type startBodyReadError struct{}

func (startBodyReadError) Read([]byte) (int, error) {
	return 0, errors.New("body read failed")
}

func TestStartAnalysisAuthenticationAndReadError(t *testing.T) {
	app, _ := newTestApp(t)
	w := startAnalysisRequest(t, app, startBodyReadError{}, "")
	checkAPIError(t, w, 401, "unauthorized")
	checkAPIErrorField(t, w, "")
	w = startAnalysisRequest(t, app, startBodyReadError{}, "7")
	checkAPIError(t, w, 400, "invalid_body")
}

func TestStartAnalysisVacancyCharacterLimit(t *testing.T) {
	for _, length := range []int{20000, 20001} {
		app, mock := newTestApp(t)
		vacancy := strings.Repeat("я", length)
		if length == 20000 {
			expectStartResume(mock)
			mock.ExpectQuery(startAnalysisInsertQuery).
				WithArgs("7", int64(12), vacancy, startVacancyHash(vacancy), startRequestIDArg{}).
				WillReturnRows(sqlmock.NewRows([]string{"job_id", "status"}).AddRow("42", "queued"))
		}
		w := startAnalysisRequest(t, app, bytes.NewReader(startAnalysisBody(t, "12", vacancy)), "7")
		if length == 20000 {
			checkStartResponse(t, w, 202, "queued")
		} else {
			checkAPIError(t, w, 422, "invalid_vacancy")
			checkAPIErrorField(t, w, "vacancy_text")
		}
	}
}

func TestStartAnalysisBodyAtLimit(t *testing.T) {
	app, mock := newTestApp(t)
	body := `{"resume_id":"12","vacancy_text":"vacancy","padding":"` +
		strings.Repeat("a", maxBody-len(`{"resume_id":"12","vacancy_text":"vacancy","padding":""}`)) + `"}`
	if len(body) != maxBody {
		t.Fatal("invalid boundary test body")
	}
	expectStartResume(mock)
	mock.ExpectQuery(startAnalysisInsertQuery).
		WithArgs("7", int64(12), "vacancy", startVacancyHash("vacancy"), startRequestIDArg{}).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "status"}).AddRow("42", "queued"))
	w := startAnalysisRequest(t, app, strings.NewReader(body), "7")
	checkStartResponse(t, w, 202, "queued")
}

func TestStartAnalysisResumeChecks(t *testing.T) {
	future, past := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	for _, test := range []struct {
		name    string
		owner   int64
		state   string
		text    any
		reason  any
		expires time.Time
		want    int
		code    string
		field   string
	}{
		{"other owner even expired", 8, "parsed", "resume", nil, past, 403, "forbidden", ""},
		{"expired", 7, "parsed", "resume", nil, past, 410, "resume_expired", "resume_id"},
		{"not parsed", 7, "accepted", nil, nil, future, 409, "resume_not_ready", "resume_id"},
		{"rejected", 7, "rejected", nil, "В файле нет текста", future, 422, "unprocessable_entity", "resume_id"},
		{"rejected without reason", 7, "rejected", nil, nil, future, 422, "unprocessable_entity", "resume_id"},
		{"parsed NULL text", 7, "parsed", nil, nil, future, 422, "unprocessable_entity", "resume_id"},
		{"parsed empty text", 7, "parsed", " \t", nil, future, 422, "unprocessable_entity", "resume_id"},
		{"unknown state", 7, "unknown", "resume", nil, future, 500, "internal_error", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			mock.ExpectQuery(startAnalysisResumeQuery).WithArgs(int64(12)).
				WillReturnRows(sqlmock.NewRows([]string{"user_id", "status", "extracted_text", "rejection_reason", "expires_at"}).
					AddRow(test.owner, test.state, test.text, test.reason, test.expires))
			w := startAnalysisRequest(t, app, bytes.NewReader(startAnalysisBody(t, "12", "vacancy")), "7")
			checkAPIError(t, w, test.want, test.code)
			checkAPIErrorField(t, w, test.field)
		})
	}
	for _, missing := range []bool{true, false} {
		app, mock := newTestApp(t)
		dbErr := errors.New("database unavailable")
		if missing {
			dbErr = sql.ErrNoRows
		}
		mock.ExpectQuery(startAnalysisResumeQuery).WithArgs(int64(12)).WillReturnError(dbErr)
		w := startAnalysisRequest(t, app, bytes.NewReader(startAnalysisBody(t, "12", "vacancy")), "7")
		if missing {
			checkAPIError(t, w, 404, "not_found")
		} else {
			checkAPIError(t, w, 500, "internal_error")
		}
	}
}

func TestStartAnalysisCreateErrors(t *testing.T) {
	for _, test := range []struct {
		name      string
		insertErr error
		lookupErr error
		want      int
		code      string
		field     string
	}{
		{"database error", errors.New("database unavailable"), nil, 500, "internal_error", ""},
		{"resume deleted", &pgconn.PgError{Code: "23503", ConstraintName: "analysis_jobs_resume_id_fkey"}, nil, 410, "resume_unavailable", "resume_id"},
		{"other constraint", &pgconn.PgError{Code: "23503", ConstraintName: "other_constraint"}, nil, 500, "internal_error", ""},
		{"existing job disappeared", sql.ErrNoRows, sql.ErrNoRows, 410, "resume_unavailable", "resume_id"},
		{"lookup database error", sql.ErrNoRows, errors.New("database unavailable"), 500, "internal_error", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			expectStartResume(mock)
			mock.ExpectQuery(startAnalysisInsertQuery).WillReturnError(test.insertErr)
			if test.lookupErr != nil {
				mock.ExpectQuery(startAnalysisExistingQuery).WillReturnError(test.lookupErr)
			}
			w := startAnalysisRequest(t, app, bytes.NewReader(startAnalysisBody(t, "12", "vacancy")), "7")
			checkAPIError(t, w, test.want, test.code)
			checkAPIErrorField(t, w, test.field)
		})
	}
}

const analysisStatusResumeQuery = `SELECT user_id, expires_at FROM resumes WHERE resume_id = $1`

func analysisStatusRequest(t *testing.T, app *App, id string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/analyses/"+id, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	app.Routes().ServeHTTP(w, r)
	checkRequestID(t, w)
	return w
}

func analysisStatusCookie(t *testing.T, app *App, ttl time.Duration) *http.Cookie {
	t.Helper()
	token, err := app.Sessions.Create("7", ttl)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: "edu_session", Value: token}
}

func analysisStatusValues(state string) []driver.Value {
	created := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	values := []driver.Value{
		int64(42), int64(7), int64(12), "private vacancy", "private hash", state,
		nil, nil, nil, nil, nil, "original-post-request-id", created, nil, nil,
	}
	if state != "queued" {
		values[13] = created.Add(time.Second)
	}
	if state == "done" || state == "failed" {
		values[14] = created.Add(2 * time.Second)
	}
	if state == "done" {
		values[6], values[7] = []byte(`{"score":75}`), "test-v1"
	}
	if state == "failed" {
		values[8], values[9] = "analysis_timeout", "Анализ не завершился вовремя. Повторите позже"
	}
	return values
}

func expectAnalysisStatusJob(mock sqlmock.Sqlmock, values []driver.Value) {
	mock.ExpectQuery(analysisJobReadQuery).WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows(analysisJobReadColumns).AddRow(values...))
}

func expectAnalysisStatusResume(mock sqlmock.Sqlmock, owner int64, expires time.Time) {
	mock.ExpectQuery(analysisStatusResumeQuery).WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "expires_at"}).AddRow(owner, expires))
}

func TestGetAnalysisStatusStates(t *testing.T) {
	for _, state := range []string{"queued", "running", "done", "failed"} {
		t.Run(state, func(t *testing.T) {
			app, mock := newTestApp(t)
			values := analysisStatusValues(state)
			expectAnalysisStatusJob(mock, values)
			expectAnalysisStatusResume(mock, 7, time.Now().Add(time.Hour))
			w := analysisStatusRequest(t, app, "42", analysisStatusCookie(t, app, time.Hour))
			checkPublicResponse(t, w.Body.Bytes(), "AnalysisStatus")
			if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" ||
				w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
				t.Fatalf("unexpected response: %d %v %s", w.Code, w.Header(), w.Body.String())
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if string(body["job_id"]) != `"42"` || string(body["status"]) != `"`+state+`"` {
				t.Fatal("wrong job or status:", w.Body.String())
			}
			for column, key := range map[int]string{12: "created_at", 13: "started_at", 14: "finished_at"} {
				raw, exists := body[key]
				if !exists {
					t.Fatal("missing date:", key)
				}
				if values[column] == nil {
					if string(raw) != "null" {
						t.Fatal("unset date must be null:", key)
					}
				} else {
					var date time.Time
					if err := json.Unmarshal(raw, &date); err != nil || !date.Equal(values[column].(time.Time)) {
						t.Fatal("wrong date:", key, string(raw))
					}
				}
			}
			_, hasResult := body["result"]
			_, hasSource := body["score_source"]
			_, hasVacancy := body["vacancy_text"]
			_, hasError := body["error"]
			if hasResult != (state == "done") || hasSource != (state == "done") ||
				hasVacancy != (state == "done") || hasError != (state == "failed") {
				t.Fatal("unexpected state-dependent fields:", w.Body.String())
			}
			if state == "done" {
				var result struct {
					Score int `json:"score"`
				}
				if err := json.Unmarshal(body["result"], &result); err != nil || result.Score != 75 ||
					string(body["score_source"]) != `"test-v1"` ||
					string(body["vacancy_text"]) != `"private vacancy"` {
					t.Fatal("result must be an embedded JSON object:", w.Body.String())
				}
			}
			if state == "failed" {
				var apiErr APIError
				if err := json.Unmarshal(body["error"], &apiErr); err != nil {
					t.Fatal(err)
				}
				if apiErr.Code != values[8] || apiErr.Message != values[9] || apiErr.RequestID != values[11] ||
					apiErr.RequestID == w.Header().Get("X-Request-ID") {
					t.Fatal("failed job must preserve the original POST error and request ID")
				}
				checkAPIErrorField(t, w, "")
			}
			for _, key := range []string{"user_id", "resume_id", "vacancy_hash", "request_id", "error_code"} {
				if _, exists := body[key]; exists {
					t.Fatal("internal field leaked:", key)
				}
			}
		})
	}
}

func TestGetAnalysisStatusInvalidIDAndAuthentication(t *testing.T) {
	for _, id := range []string{"abc", "0", "-1", "9223372036854775808"} {
		t.Run(id, func(t *testing.T) {
			app, _ := newTestApp(t)
			w := analysisStatusRequest(t, app, id, analysisStatusCookie(t, app, time.Hour))
			checkAPIError(t, w, 400, "bad_request")
			checkAPIErrorField(t, w, "job_id")
		})
	}
	app, _ := newTestApp(t)
	w := analysisStatusRequest(t, app, "42", nil)
	checkAPIError(t, w, 401, "unauthorized")
	w = analysisStatusRequest(t, app, "42", analysisStatusCookie(t, app, -time.Second))
	checkAPIError(t, w, 401, "session_expired")
}

func TestGetAnalysisStatusAccessAndReadErrors(t *testing.T) {
	for _, test := range []struct {
		name        string
		jobErr      error
		jobOwner    int64
		resumeErr   error
		resumeOwner int64
		expired     bool
		want        int
		code        string
	}{
		{"missing job", sql.ErrNoRows, 7, nil, 7, false, 404, "not_found"},
		{"job database error", errors.New("database unavailable"), 7, nil, 7, false, 500, "internal_error"},
		{"other job owner", nil, 8, nil, 7, false, 403, "forbidden"},
		{"missing resume", nil, 7, sql.ErrNoRows, 7, false, 410, "resume_unavailable"},
		{"resume database error", nil, 7, errors.New("database unavailable"), 7, false, 500, "internal_error"},
		{"other resume owner even expired", nil, 7, nil, 8, true, 403, "forbidden"},
		{"expired resume", nil, 7, nil, 7, true, 410, "resume_expired"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			if test.jobErr != nil {
				mock.ExpectQuery(analysisJobReadQuery).WithArgs(int64(42)).WillReturnError(test.jobErr)
			} else {
				values := analysisStatusValues("done")
				values[1] = test.jobOwner
				expectAnalysisStatusJob(mock, values)
				if test.jobOwner == 7 {
					if test.resumeErr != nil {
						mock.ExpectQuery(analysisStatusResumeQuery).WithArgs(int64(12)).WillReturnError(test.resumeErr)
					} else {
						expires := time.Now().Add(time.Hour)
						if test.expired {
							expires = time.Now().Add(-time.Hour)
						}
						expectAnalysisStatusResume(mock, test.resumeOwner, expires)
					}
				}
			}
			w := analysisStatusRequest(t, app, "42", analysisStatusCookie(t, app, time.Hour))
			checkAPIError(t, w, test.want, test.code)
			checkAPIErrorField(t, w, "")
		})
	}
}

func TestGetAnalysisStatusCorruptStoredState(t *testing.T) {
	for _, test := range []struct {
		name   string
		state  string
		column int
		value  driver.Value
	}{
		{"missing result", "done", 6, nil},
		{"invalid JSON", "done", 6, []byte("{")},
		{"array result", "done", 6, []byte("[]")},
		{"null result", "done", 6, []byte("null")},
		{"scalar result", "done", 6, []byte("42")},
		{"missing source", "done", 7, nil},
		{"empty source", "done", 7, " "},
		{"missing error code", "failed", 8, nil},
		{"empty error code", "failed", 8, " "},
		{"missing error message", "failed", 9, nil},
		{"empty error message", "failed", 9, " "},
		{"missing original request ID", "failed", 11, ""},
		{"unknown state", "unknown", 5, "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			values := analysisStatusValues(test.state)
			values[test.column] = test.value
			expectAnalysisStatusJob(mock, values)
			expectAnalysisStatusResume(mock, 7, time.Now().Add(time.Hour))
			w := analysisStatusRequest(t, app, "42", analysisStatusCookie(t, app, time.Hour))
			checkAPIError(t, w, 500, "internal_error")
			checkAPIErrorField(t, w, "")
		})
	}
}

func TestGetAnalysisStatusFailedField(t *testing.T) {
	app, mock := newTestApp(t)
	values := analysisStatusValues("failed")
	values[10] = "vacancy_text"
	expectAnalysisStatusJob(mock, values)
	expectAnalysisStatusResume(mock, 7, time.Now().Add(time.Hour))
	w := analysisStatusRequest(t, app, "42", analysisStatusCookie(t, app, time.Hour))
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
	}
	checkAPIErrorField(t, w, "vacancy_text")
}

type panicAnalyzer struct{}

func (panicAnalyzer) Source() string { return "test-v1" }

func (panicAnalyzer) Analyze(context.Context, string, string) (analysis.AnalysisResult, error) {
	panic("HTTP handler must enqueue work without calling the analyzer")
}
