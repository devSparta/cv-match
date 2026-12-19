package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"edu.local/backend/internal/requestid"
)

const analysisPollInterval = time.Second
const analysisTimeout = 30 * time.Second
const analysisDBTimeout = 5 * time.Second

func (app *Service) recoverInterruptedAnalysisJobs(ctx context.Context) error {
	query := `UPDATE analysis_jobs
		SET status = 'failed', result = NULL, score_source = NULL,
			error_code = 'analysis_interrupted',
			error_message = 'Сервер перезапущен во время анализа',
			error_field = NULL, finished_at = now()
		WHERE status = 'running'
	`

	if _, err := app.DB.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("recover interrupted analysis jobs: %w", err)
	}
	return nil
}

func (app *Service) processAnalysisJob(ctx context.Context, job AnalysisJob) error {
	jobId, err := strconv.ParseInt(job.JobID, 10, 64)
	if err != nil || jobId <= 0 {
		return fmt.Errorf("process analysis job: invalid job ID %q", job.JobID)
	}

	ctx = requestid.WithContext(ctx, job.RequestID)
	fail := func(code string, message string, field string) error {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), analysisDBTimeout)
		defer cancel()

		err := app.failAnalysisJob(saveCtx, jobId, code, message, field)
		if errors.Is(err, ErrAnalysisJobNotRunning) {
			return nil
		}
		if err != nil {
			return err
		}

		log.Printf("analysis job_id=%s request_id=%s status=failed code=%s", job.JobID, job.RequestID, code)
		return nil
	}

	var expiresAt time.Time
	interrupted := func(cause error) error {
		if !expiresAt.IsZero() && !expiresAt.After(time.Now()) {
			return fail("resume_expired", "Срок хранения резюме истёк. Загрузите файл заново", "resume_id")
		}

		if errors.Is(cause, context.DeadlineExceeded) {
			return fail("analysis_timeout", "Анализ занял слишком много времени", "")
		}

		return fail("analysis_interrupted", "Обработка прервана из-за остановки сервера", "")
	}

	processCtx, cancelProcess := context.WithTimeout(ctx, analysisTimeout)
	defer cancelProcess()

	if err := processCtx.Err(); err != nil {
		return interrupted(err)
	}

	query := `SELECT user_id, status, extracted_text, rejection_reason, expires_at
		FROM resumes
		WHERE resume_id = $1`

	var ownerId, status string
	var resumeText, rejectionReason sql.NullString

	readCtx, cancelRead := context.WithTimeout(processCtx, analysisDBTimeout)

	err = app.DB.QueryRowContext(readCtx, query, job.ResumeID).
		Scan(&ownerId, &status, &resumeText, &rejectionReason, &expiresAt)
	cancelRead()

	if err != nil {
		if processCtx.Err() != nil {
			return interrupted(processCtx.Err())
		}

		if errors.Is(err, sql.ErrNoRows) {
			return fail("resume_unavailable", "Резюме больше недоступно. Загрузите файл заново", "resume_id")
		}

		return errors.Join(fmt.Errorf("read resume for analysis: %w", err),
			fail("internal_error", "Не удалось получить данные для анализа", ""))
	}

	if ownerId != job.UserID {
		return fail("forbidden", "Нет доступа к чужому резюме", "resume_id")
	}

	if !expiresAt.After(time.Now()) {
		return interrupted(context.DeadlineExceeded)
	}

	if status == "rejected" {
		message := rejectionReason.String

		if strings.TrimSpace(message) == "" {
			message = "Резюме отклонено. Загрузите корректный текстовый файл"
		}

		return fail("resume_rejected", message, "resume_id")
	}

	text := strings.TrimSpace(resumeText.String)
	if status != "parsed" || text == "" {
		return fail("resume_not_ready", "Сначала разберите резюме с непустым текстом", "resume_id")
	}

	vacancyText := strings.TrimSpace(job.VacancyText)
	if vacancyText == "" || utf8.RuneCountInString(vacancyText) > 20000 {
		return fail("invalid_vacancy", "Добавьте текст вакансии длиной от 1 до 20000 символов", "vacancy_text")
	}

	if app.Analyzer == nil {
		return fail("analysis_unavailable", "Сервис анализа не настроен", "")
	}

	source := app.Analyzer.Source()
	if strings.TrimSpace(source) == "" {
		return fail("analysis_unavailable", "Источник результата анализа не настроен", "")
	}

	modelCtx, cancelModel := context.WithDeadline(processCtx, expiresAt)
	defer cancelModel()

	if err := modelCtx.Err(); err != nil {
		return interrupted(err)
	}

	start := time.Now()
	result, err := app.Analyzer.Analyze(modelCtx, text, vacancyText)
	timeSpent := time.Since(start).Milliseconds()

	statusAnalyze := "ok"
	if err != nil || modelCtx.Err() != nil {
		statusAnalyze = "error"
	}

	log.Printf("analysis stage=score_call, job_id=%s, request_id=%s, duration_ms=%d, status=%s", job.JobID, requestid.FromContext(ctx), timeSpent, statusAnalyze)

	if modelCtx.Err() != nil {
		return interrupted(modelCtx.Err())
	}

	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return interrupted(err)
		case errors.Is(err, errIncompleteScoreResponse):
			return fail("incomplete_analysis_result", "Сервис анализа не вернул оценку", "")
		case errors.Is(err, errInvalidScoreResponse):
			return fail("invalid_analysis_result", "Сервис анализа вернул некорректный результат", "")
		case errors.Is(err, errScoreUnavailable):
			return fail("analysis_unavailable", "Сервис анализа временно недоступен", "")
		default:
			return fail("analysis_failed", "Не удалось выполнить анализ резюме", "")
		}
	}

	if result.Score < 0 || result.Score > 100 {
		return fail("invalid_analysis_result", "Сервис анализа вернул некорректный результат", "")
	}

	body, err := json.Marshal(result)
	if err != nil {
		return fail("invalid_analysis_result", "Не удалось подготовить результат анализа", "")
	}

	if err := modelCtx.Err(); err != nil {
		return interrupted(err)
	}

	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), analysisDBTimeout)
	err = app.completeAnalysisJob(saveCtx, jobId, body, source)
	cancelSave()

	if errors.Is(err, ErrAnalysisJobNotRunning) {
		return nil
	}

	if err != nil {
		return errors.Join(err, fail("internal_error", "Не удалось сохранить результат анализа", ""))
	}

	log.Printf("analysis job_id=%s request_id=%s status=done", job.JobID, job.RequestID)
	return nil
}

func (app *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(analysisPollInterval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}

		recoveryCtx, cancel := context.WithTimeout(ctx, analysisDBTimeout)
		err := app.recoverInterruptedAnalysisJobs(recoveryCtx)
		cancel()

		if err == nil {
			break
		}

		if ctx.Err() != nil {
			return
		}

		log.Printf("analysis worker recovery: %v", err)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}

	for {
		if ctx.Err() != nil {
			return
		}

		claimCtx, cancel := context.WithTimeout(ctx, analysisDBTimeout)
		job, found, err := app.claimNextAnalysisJob(claimCtx)
		cancel()

		if err != nil {
			if ctx.Err() != nil {
				return
			}

			log.Printf("analysis worker claim: %v", err)
		} else if found {
			if err := app.processAnalysisJob(ctx, job); err != nil {
				log.Printf("analysis job_id=%s request_id=%s: %v", job.JobID, job.RequestID, err)
				jobId, parseErr := strconv.ParseInt(job.JobID, 10, 64)
				if parseErr != nil || jobId <= 0 {
					continue
				}

				for ctx.Err() == nil {
					saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), analysisDBTimeout)
					saveErr := app.failAnalysisJob(saveCtx, jobId, "internal_error", "Не удалось сохранить итог выполнения анализа", "")
					cancelSave()
					if saveErr == nil || errors.Is(saveErr, ErrAnalysisJobNotRunning) {
						break
					}

					log.Printf("analysis job_id=%s request_id=%s finalization retry: %v", job.JobID, job.RequestID, saveErr)

					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
					}
				}
			}
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
