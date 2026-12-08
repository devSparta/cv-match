package analysis

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

const analysisJobReadQuery = `SELECT job_id, user_id, resume_id, vacancy_text, vacancy_hash,
	status, result, score_source, error_code, error_message, error_field,
	request_id, created_at, started_at, finished_at
	FROM analysis_jobs WHERE job_id = $1`

var analysisJobReadColumns = []string{
	"job_id", "user_id", "resume_id", "vacancy_text", "vacancy_hash",
	"status", "result", "score_source", "error_code", "error_message", "error_field",
	"request_id", "created_at", "started_at", "finished_at",
}

func TestGetAnalysisJob(t *testing.T) {
	created := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	started := created.Add(time.Second)
	finished := started.Add(2 * time.Second)

	for _, status := range []string{"queued", "running", "done", "failed"} {
		t.Run(status, func(t *testing.T) {
			app, mock := newTestService(t)
			want := AnalysisJob{
				JobID:       "42",
				UserID:      "7",
				ResumeID:    12,
				VacancyText: "Учебная вакансия Go-разработчика",
				VacancyHash: strings.Repeat("a", 64),
				Status:      status,
				RequestID:   "request-123",
				CreatedAt:   created,
			}
			var result, source, errorCode, errorMessage, errorField driver.Value
			var startedValue, finishedValue driver.Value
			if status != "queued" {
				startedValue = started
				want.StartedAt = sql.NullTime{Time: started, Valid: true}
			}
			if status == "done" || status == "failed" {
				finishedValue = finished
				want.FinishedAt = sql.NullTime{Time: finished, Valid: true}
			}
			if status == "done" {
				result = []byte(`{"score":75}`)
				source = "stub-v1"
				want.Result = json.RawMessage(`{"score":75}`)
				want.ScoreSource = sql.NullString{String: "stub-v1", Valid: true}
			}
			if status == "failed" {
				errorCode = "resume_not_ready"
				errorMessage = "Сначала разберите резюме"
				errorField = "resume_id"
				want.ErrorCode = sql.NullString{String: "resume_not_ready", Valid: true}
				want.ErrorMessage = sql.NullString{String: "Сначала разберите резюме", Valid: true}
				want.ErrorField = sql.NullString{String: "resume_id", Valid: true}
			}

			rows := sqlmock.NewRows(analysisJobReadColumns).AddRow(
				int64(42), int64(7), int64(12), want.VacancyText, want.VacancyHash,
				status, result, source, errorCode, errorMessage, errorField,
				want.RequestID, created, startedValue, finishedValue,
			)
			mock.ExpectQuery(analysisJobReadQuery).WithArgs(int64(42)).WillReturnRows(rows)
			got, err := app.Get(context.Background(), 42)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("job: got %#v, want %#v", got, want)
			}
		})
	}
}

func TestGetAnalysisJobErrors(t *testing.T) {
	for _, queryErr := range []error{sql.ErrNoRows, errors.New("database unavailable")} {
		t.Run(queryErr.Error(), func(t *testing.T) {
			app, mock := newTestService(t)
			mock.ExpectQuery(analysisJobReadQuery).WithArgs(int64(42)).WillReturnError(queryErr)
			job, err := app.Get(context.Background(), 42)
			if !errors.Is(err, queryErr) || err == queryErr {
				t.Fatalf("expected wrapped original error, got %v", err)
			}
			if !reflect.DeepEqual(job, AnalysisJob{}) {
				t.Fatal("an error must return an empty job")
			}
		})
	}
}

func TestGetAnalysisJobScanError(t *testing.T) {
	app, mock := newTestService(t)
	rows := sqlmock.NewRows(analysisJobReadColumns).AddRow(
		int64(42), int64(7), int64(12), "vacancy", "hash",
		"queued", nil, nil, nil, nil, nil,
		"request-123", "invalid timestamp", nil, nil,
	)
	mock.ExpectQuery(analysisJobReadQuery).WithArgs(int64(42)).WillReturnRows(rows)
	job, err := app.Get(context.Background(), 42)
	if err == nil || !strings.Contains(err.Error(), "get analysis job:") {
		t.Fatalf("expected contextual scan error, got %v", err)
	}
	if !reflect.DeepEqual(job, AnalysisJob{}) {
		t.Fatal("scan failure must not return a partially filled job")
	}
}

func TestGetAnalysisJobCanceled(t *testing.T) {
	app, _ := newTestService(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	job, err := app.Get(ctx, 42)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(job, AnalysisJob{}) {
		t.Fatal("canceled query must return an empty job")
	}
}

const analysisJobClaimQuery = `WITH next_job AS (
	SELECT job_id FROM analysis_jobs WHERE status = 'queued'
	ORDER BY created_at, job_id LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE analysis_jobs AS job SET status = 'running', started_at = now()
FROM next_job WHERE job.job_id = next_job.job_id AND job.status = 'queued'
RETURNING job.job_id, job.user_id, job.resume_id, job.vacancy_text, job.vacancy_hash,
	job.status, job.result, job.score_source, job.error_code, job.error_message, job.error_field,
	job.request_id, job.created_at, job.started_at, job.finished_at`

const analysisJobCompleteQuery = `UPDATE analysis_jobs
	SET status = 'done', result = $1::jsonb, score_source = $2,
		error_code = NULL, error_message = NULL, error_field = NULL, finished_at = now()
	WHERE job_id = $3 AND status = 'running'`

const analysisJobFailQuery = `UPDATE analysis_jobs
	SET status = 'failed', result = NULL, score_source = NULL,
		error_code = $1, error_message = $2, error_field = NULLIF($3, ''), finished_at = now()
	WHERE job_id = $4 AND status = 'running'`

func TestClaimNextAnalysisJob(t *testing.T) {
	app, mock := newTestService(t)
	created := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	started := created.Add(time.Second)
	want := AnalysisJob{
		JobID:       "42",
		UserID:      "7",
		ResumeID:    12,
		VacancyText: "Учебная вакансия",
		VacancyHash: strings.Repeat("a", 64),
		Status:      "running",
		RequestID:   "original-request-id",
		CreatedAt:   created,
		StartedAt:   sql.NullTime{Time: started, Valid: true},
	}
	rows := sqlmock.NewRows(analysisJobReadColumns).AddRow(
		int64(42), int64(7), int64(12), want.VacancyText, want.VacancyHash,
		"running", nil, nil, nil, nil, nil, want.RequestID, created, started, nil,
	)
	mock.ExpectQuery(analysisJobClaimQuery).WillReturnRows(rows)
	job, found, err := app.claimNextAnalysisJob(context.Background())
	if err != nil || !found || !reflect.DeepEqual(job, want) {
		t.Fatalf("claim: job=%#v, found=%v, err=%v", job, found, err)
	}
}

func TestClaimNextAnalysisJobEmpty(t *testing.T) {
	app, mock := newTestService(t)
	mock.ExpectQuery(analysisJobClaimQuery).
		WillReturnRows(sqlmock.NewRows(analysisJobReadColumns))
	job, found, err := app.claimNextAnalysisJob(context.Background())
	if err != nil || found || !reflect.DeepEqual(job, AnalysisJob{}) {
		t.Fatalf("empty queue: job=%#v, found=%v, err=%v", job, found, err)
	}
}

func TestClaimNextAnalysisJobErrors(t *testing.T) {
	t.Run("database error", func(t *testing.T) {
		app, mock := newTestService(t)
		queryErr := errors.New("database unavailable")
		mock.ExpectQuery(analysisJobClaimQuery).WillReturnError(queryErr)
		job, found, err := app.claimNextAnalysisJob(context.Background())
		if !errors.Is(err, queryErr) || err == queryErr || found ||
			!reflect.DeepEqual(job, AnalysisJob{}) {
			t.Fatalf("claim error: job=%#v, found=%v, err=%v", job, found, err)
		}
	})
	t.Run("scan error", func(t *testing.T) {
		app, mock := newTestService(t)
		rows := sqlmock.NewRows(analysisJobReadColumns).AddRow(
			int64(42), int64(7), int64(12), "vacancy", "hash",
			"running", nil, nil, nil, nil, nil, "request-id", "invalid timestamp", nil, nil,
		)
		mock.ExpectQuery(analysisJobClaimQuery).WillReturnRows(rows)
		job, found, err := app.claimNextAnalysisJob(context.Background())
		if err == nil || !strings.Contains(err.Error(), "claim next analysis job:") ||
			found || !reflect.DeepEqual(job, AnalysisJob{}) {
			t.Fatalf("scan error: job=%#v, found=%v, err=%v", job, found, err)
		}
	})
	t.Run("canceled context", func(t *testing.T) {
		app, _ := newTestService(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		job, found, err := app.claimNextAnalysisJob(ctx)
		if !errors.Is(err, context.Canceled) || found || !reflect.DeepEqual(job, AnalysisJob{}) {
			t.Fatalf("canceled claim: job=%#v, found=%v, err=%v", job, found, err)
		}
	})
}

func TestAnalysisJobFinalization(t *testing.T) {
	dbErr := errors.New("database unavailable")
	affectedErr := errors.New("affected rows unavailable")

	for _, operation := range []struct {
		name  string
		query string
		args  []driver.Value
		call  func(*Service, context.Context) error
	}{
		{
			name: "complete", query: analysisJobCompleteQuery,
			args: []driver.Value{`{"score":75}`, "stub-v1", int64(42)},
			call: func(app *Service, ctx context.Context) error {
				return app.completeAnalysisJob(ctx, 42, json.RawMessage(`{"score":75}`), "stub-v1")
			},
		},
		{
			name: "fail with field", query: analysisJobFailQuery,
			args: []driver.Value{"resume_not_ready", "Сначала разберите резюме", "resume_id", int64(42)},
			call: func(app *Service, ctx context.Context) error {
				return app.failAnalysisJob(ctx, 42, "resume_not_ready", "Сначала разберите резюме", "resume_id")
			},
		},
		{
			name: "fail without field", query: analysisJobFailQuery,
			args: []driver.Value{"analysis_timeout", "Анализ занял слишком много времени", "", int64(42)},
			call: func(app *Service, ctx context.Context) error {
				return app.failAnalysisJob(ctx, 42, "analysis_timeout", "Анализ занял слишком много времени", "")
			},
		},
	} {
		for _, test := range []struct {
			name string
			want error
		}{
			{"success", nil},
			{"missing or already finalized", ErrAnalysisJobNotRunning},
			{"database error", dbErr},
			{"rows affected error", affectedErr},
			{"canceled context", context.Canceled},
		} {
			t.Run(operation.name+"/"+test.name, func(t *testing.T) {
				app, mock := newTestService(t)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if test.want == context.Canceled {
					cancel()
				} else {
					q := mock.ExpectExec(operation.query).WithArgs(operation.args...)
					switch test.want {
					case nil:
						q.WillReturnResult(sqlmock.NewResult(0, 1))
					case ErrAnalysisJobNotRunning:
						q.WillReturnResult(sqlmock.NewResult(0, 0))
					case dbErr:
						q.WillReturnError(dbErr)
					case affectedErr:
						q.WillReturnResult(sqlmock.NewErrorResult(affectedErr))
					}
				}
				err := operation.call(app, ctx)
				if test.want == nil {
					if err != nil {
						t.Fatal(err)
					}
				} else if !errors.Is(err, test.want) || err == test.want {
					t.Fatalf("expected wrapped %v, got %v", test.want, err)
				}
			})
		}
	}
}

func TestCompleteAnalysisJobInvalidResult(t *testing.T) {
	for _, result := range []string{"", "{", "null", "[]", "42", `"text"`} {
		t.Run("result="+result, func(t *testing.T) {
			app, _ := newTestService(t)
			if err := app.completeAnalysisJob(context.Background(), 42, json.RawMessage(result), "stub-v1"); err == nil {
				t.Fatal("non-object or invalid JSON result must be rejected before the database call")
			}
		})
	}
	for _, source := range []string{"", " \t\n"} {
		t.Run("empty source="+source, func(t *testing.T) {
			app, _ := newTestService(t)
			if err := app.completeAnalysisJob(context.Background(), 42, json.RawMessage(`{"score":75}`), source); err == nil {
				t.Fatal("empty score source must be rejected before the database call")
			}
		})
	}
}

func TestFailAnalysisJobInvalidError(t *testing.T) {
	for _, test := range []struct {
		code    string
		message string
	}{
		{"", "Ошибка анализа"},
		{" \t", "Ошибка анализа"},
		{"analysis_failed", ""},
		{"analysis_failed", "\n"},
	} {
		t.Run(test.code+"/"+test.message, func(t *testing.T) {
			app, _ := newTestService(t)
			if err := app.failAnalysisJob(context.Background(), 42, test.code, test.message, ""); err == nil {
				t.Fatal("error code and message must be present before the database call")
			}
		})
	}
}
