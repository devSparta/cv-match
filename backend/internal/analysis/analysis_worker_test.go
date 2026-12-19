package analysis

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"edu.local/backend/internal/requestid"
)

const analysisRecoveryQuery = `UPDATE analysis_jobs
	SET status = 'failed', result = NULL, score_source = NULL,
		error_code = 'analysis_interrupted',
		error_message = 'Сервер перезапущен во время анализа',
		error_field = NULL, finished_at = now()
	WHERE status = 'running'`

const analysisResumeQuery = `SELECT user_id, status, extracted_text, rejection_reason, expires_at
	FROM resumes WHERE resume_id = $1`

var analysisResumeColumns = []string{"user_id", "status", "extracted_text", "rejection_reason", "expires_at"}

type workerTestAnalyzer struct {
	source  string
	analyze func(context.Context, string, string) (AnalysisResult, error)
}

func (a workerTestAnalyzer) Source() string {
	return a.source
}

func (a workerTestAnalyzer) Analyze(ctx context.Context, resumeText string, vacancyText string) (AnalysisResult, error) {
	return a.analyze(ctx, resumeText, vacancyText)
}

func workerTestJob() AnalysisJob {
	return AnalysisJob{
		JobID: "42", UserID: "7", ResumeID: 12, Status: "running",
		VacancyText: "  Учебная вакансия  ", RequestID: "original-request-id",
	}
}

func expectAnalysisResume(mock sqlmock.Sqlmock, expires time.Time) {
	mock.ExpectQuery(analysisResumeQuery).WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows(analysisResumeColumns).
			AddRow("7", "parsed", "  Учебное резюме\n", nil, expires))
}

func expectAnalysisFailure(mock sqlmock.Sqlmock, code string, message string, field string) {
	mock.ExpectExec(analysisJobFailQuery).WithArgs(code, message, field, int64(42)).
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestRecoverInterruptedAnalysisJobs(t *testing.T) {
	for _, affected := range []int64{0, 3} {
		app, mock := newTestService(t)
		mock.ExpectExec(analysisRecoveryQuery).WillReturnResult(sqlmock.NewResult(0, affected))
		if err := app.recoverInterruptedAnalysisJobs(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("database error", func(t *testing.T) {
		app, mock := newTestService(t)
		dbErr := errors.New("database unavailable")
		mock.ExpectExec(analysisRecoveryQuery).WillReturnError(dbErr)
		if err := app.recoverInterruptedAnalysisJobs(context.Background()); !errors.Is(err, dbErr) || err == dbErr {
			t.Fatal("original database error must be wrapped:", err)
		}
	})
}

func TestProcessAnalysisJobSuccess(t *testing.T) {
	for _, capByResume := range []bool{false, true} {
		name := "analysis timeout"
		if capByResume {
			name = "resume expiration"
		}
		t.Run(name, func(t *testing.T) {
			app, mock := newTestService(t)
			expires := time.Now().Add(time.Hour)
			if capByResume {
				expires = time.Now().Add(10 * time.Second)
			}
			calls := 0
			app.Analyzer = workerTestAnalyzer{
				source: "test-v1",
				analyze: func(ctx context.Context, text string, vacancy string) (AnalysisResult, error) {
					calls++
					if text != "Учебное резюме" || vacancy != "Учебная вакансия" {
						t.Fatal("wrong analysis input")
					}
					if requestid.FromContext(ctx) != "original-request-id" {
						t.Fatal("original request ID was lost")
					}
					deadline, ok := ctx.Deadline()
					if !ok || time.Until(deadline) > analysisTimeout {
						t.Fatal("analysis deadline is missing or too late")
					}
					if capByResume && !deadline.Equal(expires) {
						t.Fatal("analysis must stop by resume expiration")
					}
					return AnalysisResult{Score: 75}, nil
				},
			}
			expectAnalysisResume(mock, expires)
			mock.ExpectExec(analysisJobCompleteQuery).WithArgs(`{"score":75}`, "test-v1", int64(42)).
				WillReturnResult(sqlmock.NewResult(0, 1))
			if err := app.processAnalysisJob(context.Background(), workerTestJob()); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatal("analyzer must be called once")
			}
		})
	}
}

func TestProcessAnalysisJobInvalidInput(t *testing.T) {
	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Hour)
	for _, test := range []struct {
		name    string
		owner   string
		status  string
		text    any
		reason  any
		expires time.Time
		vacancy string
		code    string
		message string
		field   string
	}{
		{"other owner", "8", "parsed", "resume", nil, future, "vacancy", "forbidden", "Нет доступа к чужому резюме", "resume_id"},
		{"expired", "7", "parsed", "resume", nil, past, "vacancy", "resume_expired", "Срок хранения резюме истёк. Загрузите файл заново", "resume_id"},
		{"not parsed", "7", "accepted", nil, nil, future, "vacancy", "resume_not_ready", "Сначала разберите резюме с непустым текстом", "resume_id"},
		{"empty text", "7", "parsed", " \t\n", nil, future, "vacancy", "resume_not_ready", "Сначала разберите резюме с непустым текстом", "resume_id"},
		{"NULL text", "7", "parsed", nil, nil, future, "vacancy", "resume_not_ready", "Сначала разберите резюме с непустым текстом", "resume_id"},
		{"rejected", "7", "rejected", nil, "В файле нет текста", future, "vacancy", "resume_rejected", "В файле нет текста", "resume_id"},
		{"rejected without reason", "7", "rejected", nil, nil, future, "vacancy", "resume_rejected", "Резюме отклонено. Загрузите корректный текстовый файл", "resume_id"},
		{"empty vacancy", "7", "parsed", "resume", nil, future, " \t", "invalid_vacancy", "Добавьте текст вакансии длиной от 1 до 20000 символов", "vacancy_text"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestService(t)
			app.Analyzer = workerTestAnalyzer{source: "test-v1", analyze: func(context.Context, string, string) (AnalysisResult, error) {
				t.Fatal("invalid input must not reach the analyzer")
				return AnalysisResult{}, nil
			}}
			job := workerTestJob()
			job.VacancyText = test.vacancy
			mock.ExpectQuery(analysisResumeQuery).WithArgs(job.ResumeID).
				WillReturnRows(sqlmock.NewRows(analysisResumeColumns).AddRow(test.owner, test.status, test.text, test.reason, test.expires))
			expectAnalysisFailure(mock, test.code, test.message, test.field)
			if err := app.processAnalysisJob(context.Background(), job); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProcessAnalysisJobAnalyzerFailure(t *testing.T) {
	for _, test := range []struct {
		name       string
		score      int
		analyzeErr error
		code       string
		message    string
	}{
		{"model failure", 0, errors.New("private model details"), "analysis_failed", "Не удалось выполнить анализ резюме"},
		{"timeout", 0, context.DeadlineExceeded, "analysis_timeout", "Анализ занял слишком много времени"},
		{"model unavailable", 0, errScoreUnavailable, "analysis_unavailable", "Сервис анализа временно недоступен"},
		{"incomplete model response", 0, errIncompleteScoreResponse, "incomplete_analysis_result", "Сервис анализа не вернул оценку"},
		{"malformed model response", 0, errInvalidScoreResponse, "invalid_analysis_result", "Сервис анализа вернул некорректный результат"},
		{"negative score", -1, nil, "invalid_analysis_result", "Сервис анализа вернул некорректный результат"},
		{"score above limit", 101, nil, "invalid_analysis_result", "Сервис анализа вернул некорректный результат"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestService(t)
			app.Analyzer = workerTestAnalyzer{source: "test-v1", analyze: func(context.Context, string, string) (AnalysisResult, error) {
				return AnalysisResult{Score: test.score}, test.analyzeErr
			}}
			expectAnalysisResume(mock, time.Now().Add(time.Hour))
			expectAnalysisFailure(mock, test.code, test.message, "")
			if err := app.processAnalysisJob(context.Background(), workerTestJob()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProcessAnalysisJobAnalyzerUnavailable(t *testing.T) {
	for _, nilAnalyzer := range []bool{true, false} {
		app, mock := newTestService(t)
		message := "Сервис анализа не настроен"
		if !nilAnalyzer {
			message = "Источник результата анализа не настроен"
			app.Analyzer = workerTestAnalyzer{source: "", analyze: func(context.Context, string, string) (AnalysisResult, error) {
				t.Fatal("unconfigured analyzer must not be called")
				return AnalysisResult{}, nil
			}}
		}
		expectAnalysisResume(mock, time.Now().Add(time.Hour))
		expectAnalysisFailure(mock, "analysis_unavailable", message, "")
		if err := app.processAnalysisJob(context.Background(), workerTestJob()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProcessAnalysisJobPersistsAfterCancellation(t *testing.T) {
	app, mock := newTestService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.Analyzer = workerTestAnalyzer{source: "test-v1", analyze: func(ctx context.Context, text string, vacancy string) (AnalysisResult, error) {
		cancel()
		return AnalysisResult{}, ctx.Err()
	}}
	expectAnalysisResume(mock, time.Now().Add(time.Hour))
	expectAnalysisFailure(mock, "analysis_interrupted", "Обработка прервана из-за остановки сервера", "")
	if err := app.processAnalysisJob(ctx, workerTestJob()); err != nil {
		t.Fatal("failure must be saved with a fresh context:", err)
	}
}

func TestProcessAnalysisJobExpiredContext(t *testing.T) {
	app, mock := newTestService(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	expectAnalysisFailure(mock, "analysis_timeout", "Анализ занял слишком много времени", "")
	if err := app.processAnalysisJob(ctx, workerTestJob()); err != nil {
		t.Fatal("timeout must be saved with a fresh context:", err)
	}
}

func TestProcessAnalysisJobResumeReadError(t *testing.T) {
	for _, missing := range []bool{true, false} {
		app, mock := newTestService(t)
		readErr := errors.New("database unavailable")
		if missing {
			readErr = sql.ErrNoRows
		}
		mock.ExpectQuery(analysisResumeQuery).WithArgs(int64(12)).WillReturnError(readErr)
		if missing {
			expectAnalysisFailure(mock, "resume_unavailable", "Резюме больше недоступно. Загрузите файл заново", "resume_id")
		} else {
			expectAnalysisFailure(mock, "internal_error", "Не удалось получить данные для анализа", "")
		}
		err := app.processAnalysisJob(context.Background(), workerTestJob())
		if missing && err != nil || !missing && !errors.Is(err, readErr) {
			t.Fatalf("read error was handled incorrectly: %v", err)
		}
	}
}

func TestProcessAnalysisJobFinalization(t *testing.T) {
	for _, deleted := range []bool{true, false} {
		app, mock := newTestService(t)
		app.Analyzer = workerTestAnalyzer{source: "test-v1", analyze: func(context.Context, string, string) (AnalysisResult, error) {
			return AnalysisResult{Score: 75}, nil
		}}
		expectAnalysisResume(mock, time.Now().Add(time.Hour))
		q := mock.ExpectExec(analysisJobCompleteQuery).WithArgs(`{"score":75}`, "test-v1", int64(42))
		dbErr := errors.New("database unavailable")
		if deleted {
			q.WillReturnResult(sqlmock.NewResult(0, 0))
		} else {
			q.WillReturnError(dbErr)
			expectAnalysisFailure(mock, "internal_error", "Не удалось сохранить результат анализа", "")
		}
		err := app.processAnalysisJob(context.Background(), workerTestJob())
		if deleted && err != nil || !deleted && !errors.Is(err, dbErr) {
			t.Fatalf("finalization failed: %v", err)
		}
	}
}

func TestProcessAnalysisJobDeletedBeforeFailure(t *testing.T) {
	app, mock := newTestService(t)
	mock.ExpectQuery(analysisResumeQuery).WithArgs(int64(12)).WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(analysisJobFailQuery).
		WithArgs("resume_unavailable", "Резюме больше недоступно. Загрузите файл заново", "resume_id", int64(42)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := app.processAnalysisJob(context.Background(), workerTestJob()); err != nil {
		t.Fatal("deleting a resume must not recreate its job or produce a worker error:", err)
	}
}

func TestRunAnalysisWorkerStopsAfterCancellation(t *testing.T) {
	app, mock := newTestService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	app.Analyzer = workerTestAnalyzer{source: "test-v1", analyze: func(ctx context.Context, text string, vacancy string) (AnalysisResult, error) {
		calls++
		cancel()
		return AnalysisResult{}, ctx.Err()
	}}
	mock.ExpectExec(analysisRecoveryQuery).WillReturnResult(sqlmock.NewResult(0, 0))
	created := time.Now().Add(-time.Second)
	mock.ExpectQuery(analysisJobClaimQuery).WillReturnRows(sqlmock.NewRows(analysisJobReadColumns).AddRow(
		int64(42), int64(7), int64(12), "Учебная вакансия", "hash",
		"running", nil, nil, nil, nil, nil, "original-request-id", created, time.Now(), nil,
	))
	expectAnalysisResume(mock, time.Now().Add(time.Hour))
	expectAnalysisFailure(mock, "analysis_interrupted", "Обработка прервана из-за остановки сервера", "")
	done := make(chan struct{})
	go func() {
		app.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
		if calls != 1 {
			t.Fatal("worker must process the claimed job once")
		}
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("worker did not stop")
	}
}

func TestStubAnalyzerContext(t *testing.T) {
	analyzer := &StubAnalyzer{}
	result, err := analyzer.Analyze(context.Background(), "resume", "vacancy")
	if err != nil || result.Score != 50 || analyzer.Source() != "stub-v1" {
		t.Fatal("unexpected stub result:", result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := analyzer.Analyze(ctx, "resume", "vacancy"); !errors.Is(err, context.Canceled) {
		t.Fatal("already canceled context must be respected:", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	analyzer.Delay = time.Hour
	if _, err := analyzer.Analyze(ctx, "resume", "vacancy"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("stub delay must be interrupted by the deadline:", err)
	}
}

type workerCancelResult struct {
	cancel context.CancelFunc
}

func (result workerCancelResult) LastInsertId() (int64, error) {
	return 0, nil
}

func (result workerCancelResult) RowsAffected() (int64, error) {
	result.cancel()
	return 1, nil
}

func TestRunAnalysisWorkerRetriesFinalization(t *testing.T) {
	app, mock := newTestService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	app.Analyzer = workerTestAnalyzer{source: "test-v1", analyze: func(context.Context, string, string) (AnalysisResult, error) {
		calls++
		return AnalysisResult{Score: 75}, nil
	}}
	mock.ExpectExec(analysisRecoveryQuery).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(analysisJobClaimQuery).WillReturnRows(sqlmock.NewRows(analysisJobReadColumns).AddRow(
		int64(42), int64(7), int64(12), "Учебная вакансия", "hash",
		"running", nil, nil, nil, nil, nil, "original-request-id", time.Now(), time.Now(), nil,
	))
	expectAnalysisResume(mock, time.Now().Add(time.Hour))
	dbErr := errors.New("temporary database failure")
	mock.ExpectExec(analysisJobCompleteQuery).WithArgs(`{"score":75}`, "test-v1", int64(42)).WillReturnError(dbErr)
	mock.ExpectExec(analysisJobFailQuery).
		WithArgs("internal_error", "Не удалось сохранить результат анализа", "", int64(42)).WillReturnError(dbErr)
	mock.ExpectExec(analysisJobFailQuery).
		WithArgs("internal_error", "Не удалось сохранить итог выполнения анализа", "", int64(42)).
		WillReturnResult(workerCancelResult{cancel: cancel})
	done := make(chan struct{})
	go func() {
		app.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
		if calls != 1 {
			t.Fatal("finalization retry must not run the analyzer again")
		}
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("worker did not retry finalization and stop")
	}
}
