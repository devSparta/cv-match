package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrAnalysisJobNotRunning = errors.New("analysis job does not exist or is not running")

type AnalysisJob struct {
	JobID        string
	UserID       string
	RequestID    string
	ResumeID     int64
	VacancyText  string
	VacancyHash  string
	Status       string
	Result       json.RawMessage
	ScoreSource  sql.NullString
	ErrorCode    sql.NullString
	ErrorMessage sql.NullString
	ErrorField   sql.NullString
	CreatedAt    time.Time
	StartedAt    sql.NullTime
	FinishedAt   sql.NullTime
}

func (app *App) createOrGetAnalysisJob(ctx context.Context,
	userId string,
	resumeId int64,
	vacancyText string,
	requestId string,
) (AnalysisJob, error) {
	vacancyText = strings.TrimSpace(vacancyText)
	vacancyTextBytes := []byte(vacancyText)

	vacancyHashBytes32 := sha256.Sum256(vacancyTextBytes)
	vacancyHashBytes := vacancyHashBytes32[:]

	vacancyHash := hex.EncodeToString(vacancyHashBytes)

	query := `INSERT INTO analysis_jobs (user_id, resume_id, vacancy_text, vacancy_hash, request_id)
				VALUES ($1, $2, $3, $4, $5) 
				ON CONFLICT ON CONSTRAINT analysis_jobs_request_unique DO NOTHING
				RETURNING job_id, status
			`

	job := AnalysisJob{}

	err := app.DB.QueryRowContext(ctx, query, userId, resumeId, vacancyText, vacancyHash, requestId).Scan(&job.JobID, &job.Status)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return AnalysisJob{}, fmt.Errorf("create analysis job: %w", err)
	}

	if errors.Is(err, sql.ErrNoRows) {
		query = `SELECT job_id, status FROM analysis_jobs 
                	WHERE user_id = $1 AND resume_id = $2 AND vacancy_hash = $3
				`

		err := app.DB.QueryRowContext(ctx, query, userId, resumeId, vacancyHash).Scan(&job.JobID, &job.Status)
		if err != nil {
			return AnalysisJob{}, fmt.Errorf("get existing analysis job: %w", err)
		}
	}

	return job, nil
}

func (app *App) getAnalysisJob(ctx context.Context, jobId int64) (AnalysisJob, error) {
	job := AnalysisJob{}
	var result []byte

	query := `SELECT job_id, user_id, resume_id, vacancy_text, vacancy_hash,
				status, result, score_source, error_code, error_message, error_field,
				request_id, created_at, started_at, finished_at
			FROM analysis_jobs
			WHERE job_id = $1
		`

	err := app.DB.QueryRowContext(ctx, query, jobId).Scan(
		&job.JobID,
		&job.UserID,
		&job.ResumeID,
		&job.VacancyText,
		&job.VacancyHash,
		&job.Status,
		&result,
		&job.ScoreSource,
		&job.ErrorCode,
		&job.ErrorMessage,
		&job.ErrorField,
		&job.RequestID,
		&job.CreatedAt,
		&job.StartedAt,
		&job.FinishedAt,
	)
	if err != nil {
		return AnalysisJob{}, fmt.Errorf("get analysis job: %w", err)
	}

	job.Result = result
	return job, nil
}

func (app *App) claimNextAnalysisJob(ctx context.Context) (AnalysisJob, bool, error) {
	query := `WITH next_job AS (
			SELECT job_id
			FROM analysis_jobs
			WHERE status = 'queued'
			ORDER BY created_at, job_id
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE analysis_jobs AS job
		SET status = 'running', started_at = now()
		FROM next_job
		WHERE job.job_id = next_job.job_id AND job.status = 'queued'
		RETURNING job.job_id, job.user_id, job.resume_id, job.vacancy_text, job.vacancy_hash,
			job.status, job.result, job.score_source, job.error_code, job.error_message, job.error_field,
			job.request_id, job.created_at, job.started_at, job.finished_at
	`

	job := AnalysisJob{}
	var result []byte
	err := app.DB.QueryRowContext(ctx, query).Scan(
		&job.JobID,
		&job.UserID,
		&job.ResumeID,
		&job.VacancyText,
		&job.VacancyHash,
		&job.Status,
		&result,
		&job.ScoreSource,
		&job.ErrorCode,
		&job.ErrorMessage,
		&job.ErrorField,
		&job.RequestID,
		&job.CreatedAt,
		&job.StartedAt,
		&job.FinishedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return AnalysisJob{}, false, nil
	}
	if err != nil {
		return AnalysisJob{}, false, fmt.Errorf("claim next analysis job: %w", err)
	}

	job.Result = result
	return job, true, nil
}

func (app *App) completeAnalysisJob(ctx context.Context,
	jobId int64,
	result json.RawMessage,
	scoreSource string,
) error {
	var resultObject map[string]json.RawMessage
	if err := json.Unmarshal(result, &resultObject); err != nil {
		return fmt.Errorf("complete analysis job: invalid JSON result: %w", err)
	}
	if resultObject == nil {
		return fmt.Errorf("complete analysis job: result must be a JSON object")
	}
	if strings.TrimSpace(scoreSource) == "" {
		return fmt.Errorf("complete analysis job: score source is required")
	}

	query := `UPDATE analysis_jobs
		SET status = 'done', result = $1::jsonb, score_source = $2,
			error_code = NULL, error_message = NULL, error_field = NULL,
			finished_at = now()
		WHERE job_id = $3 AND status = 'running'
	`

	updated, err := app.DB.ExecContext(ctx, query, string(result), scoreSource, jobId)
	if err != nil {
		return fmt.Errorf("complete analysis job: %w", err)
	}
	affected, err := updated.RowsAffected()
	if err != nil {
		return fmt.Errorf("complete analysis job rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("complete analysis job: %w", ErrAnalysisJobNotRunning)
	}

	return nil
}

func (app *App) failAnalysisJob(ctx context.Context,
	jobId int64,
	code string,
	message string,
	field string,
) error {
	if strings.TrimSpace(code) == "" || strings.TrimSpace(message) == "" {
		return fmt.Errorf("fail analysis job: error code and message are required")
	}

	query := `UPDATE analysis_jobs
		SET status = 'failed', result = NULL, score_source = NULL,
			error_code = $1, error_message = $2, error_field = NULLIF($3, ''),
			finished_at = now()
		WHERE job_id = $4 AND status = 'running'
	`

	updated, err := app.DB.ExecContext(ctx, query, code, message, field, jobId)
	if err != nil {
		return fmt.Errorf("fail analysis job: %w", err)
	}
	affected, err := updated.RowsAffected()
	if err != nil {
		return fmt.Errorf("fail analysis job rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("fail analysis job: %w", ErrAnalysisJobNotRunning)
	}

	return nil
}
