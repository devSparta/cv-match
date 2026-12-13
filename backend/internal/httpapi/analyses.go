package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"edu.local/backend/internal/analysis"

	"github.com/jackc/pgx/v5/pgconn"
)

func (app *App) startAnalysis(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	defer r.Body.Close()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "Превышен лимит размера тела запроса", "")
		} else {
			writeError(w, r, http.StatusBadRequest, "invalid_body", "Не удалось прочитать тело запроса", "")
		}
		return
	}

	var req struct {
		ResumeID    string `json:"resume_id"`
		VacancyText string `json:"vacancy_text"`
	}
	if err = json.Unmarshal(body, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "Некорректный JSON", "")
		return
	}

	if req.ResumeID == "" {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Отсутствует resume_id", "resume_id")
		return
	}

	resumeID, err := strconv.ParseInt(req.ResumeID, 10, 64)
	if err != nil || resumeID <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный ID резюме", "resume_id")
		return
	}

	vacancyText := strings.TrimSpace(req.VacancyText)
	symbolsCount := utf8.RuneCountInString(vacancyText)

	if symbolsCount < 1 || symbolsCount > 20000 {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid_vacancy", "Текст вакансии должен быть от 1 до 20000 символов", "vacancy_text")
		return
	}

	query := `SELECT user_id, status, extracted_text, rejection_reason, expires_at FROM resumes
				WHERE resume_id = $1
			`

	var ownerID string
	var status string
	var extractedText, rejectionReason sql.NullString
	var expiresAt time.Time
	err = app.DB.QueryRowContext(r.Context(), query, resumeID).Scan(&ownerID, &status, &extractedText, &rejectionReason, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Резюме не найдено", "")
			return
		}

		log.Printf("start analysis request_id=%s read resume: %v", requestIDFromContext(r.Context()), err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		return
	}

	if ownerID != userID {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужому резюме", "")
		return
	}
	if !expiresAt.After(time.Now()) {
		writeError(w, r, http.StatusGone, "resume_expired", "Срок хранения резюме истёк. Загрузите файл заново", "resume_id")
		return
	}

	switch status {
	case "accepted":
		writeError(w, r, http.StatusConflict, "resume_not_ready", "Сначала разберите резюме", "resume_id")
		return
	case "rejected":
		message := rejectionReason.String
		if strings.TrimSpace(message) == "" {
			message = "Резюме отклонено. Загрузите корректный текстовый файл"
		}
		writeError(w, r, http.StatusUnprocessableEntity, "unprocessable_entity", message, "resume_id")
		return
	case "parsed":
		if !extractedText.Valid || strings.TrimSpace(extractedText.String) == "" {
			writeError(w, r, http.StatusUnprocessableEntity, "unprocessable_entity", "В резюме нет текста. Загрузите файл с текстом", "resume_id")
			return
		}
	default:
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось проверить готовность резюме", "")
		return
	}

	job, err := app.Analysis.CreateOrGet(r.Context(), userID, resumeID, vacancyText, requestIDFromContext(r.Context()))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, sql.ErrNoRows) || errors.As(err, &pgErr) &&
			pgErr.Code == "23503" && pgErr.ConstraintName == "analysis_jobs_resume_id_fkey" {
			writeError(w, r, http.StatusGone, "resume_unavailable", "Резюме стало недоступно. Загрузите файл заново", "resume_id")
			return
		}

		log.Printf("start analysis request_id=%s create job: %v", requestIDFromContext(r.Context()), err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось создать задачу анализа", "")
		return
	}

	var responseStatus int
	switch job.Status {
	case "queued", "running":
		responseStatus = http.StatusAccepted
	case "done", "failed":
		responseStatus = http.StatusOK
	default:
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось определить состояние задачи", "")
		return
	}

	statusURL := "/api/v1/analyses/" + job.JobID
	w.Header().Set("Location", statusURL)
	writeJSON(w, responseStatus, map[string]string{
		"job_id":     job.JobID,
		"status":     job.Status,
		"status_url": statusURL,
	})
}

func (app *App) readOwnedAnalysis(w http.ResponseWriter, r *http.Request) (analysis.AnalysisJob, bool) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return analysis.AnalysisJob{}, false
	}

	jobIDStr := r.PathValue("job_id")
	jobID, err := strconv.ParseInt(jobIDStr, 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Ошибка преобразования. Некорректный job_id", "job_id")
		return analysis.AnalysisJob{}, false
	}

	if jobID <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный номер задачи", "job_id")
		return analysis.AnalysisJob{}, false
	}

	jobAnalysis, err := app.Analysis.Get(r.Context(), jobID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Задача не найдена", "")
			return analysis.AnalysisJob{}, false
		}

		log.Printf("read analysis request_id=%s job_id=%d: %v", requestIDFromContext(r.Context()), jobID, err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		return analysis.AnalysisJob{}, false
	}

	if jobAnalysis.UserID != userID {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужой задаче", "")
		return analysis.AnalysisJob{}, false
	}

	query := `SELECT user_id, expires_at FROM resumes
				WHERE resume_id = $1
			`

	var queryUserID string
	var expiresAt time.Time
	err = app.DB.QueryRowContext(r.Context(), query, jobAnalysis.ResumeID).Scan(&queryUserID, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusGone, "resume_unavailable", "Резюме больше недоступно", "")
			return analysis.AnalysisJob{}, false
		}

		log.Printf("read analysis request_id=%s job_id=%d read resume: %v", requestIDFromContext(r.Context()), jobID, err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		return analysis.AnalysisJob{}, false
	}

	if queryUserID != userID {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужому резюме", "")
		return analysis.AnalysisJob{}, false
	}
	if !expiresAt.After(time.Now()) {
		writeError(w, r, http.StatusGone, "resume_expired", "Срок хранения резюме истёк. Загрузите файл заново", "")
		return analysis.AnalysisJob{}, false
	}

	return jobAnalysis, true
}

func (app *App) getAnalysisStatus(w http.ResponseWriter, r *http.Request) {
	jobAnalysis, ok := app.readOwnedAnalysis(w, r)
	if !ok {
		return
	}

	var resp struct {
		JobID       string          `json:"job_id"`
		Status      string          `json:"status"`
		CreatedAt   time.Time       `json:"created_at"`
		StartedAt   *time.Time      `json:"started_at"`
		FinishedAt  *time.Time      `json:"finished_at"`
		Result      json.RawMessage `json:"result,omitempty"`
		ScoreSource string          `json:"score_source,omitempty"`
		VacancyText string          `json:"vacancy_text,omitempty"`
		Error       *APIError       `json:"error,omitempty"`
	}

	resp.JobID = jobAnalysis.JobID
	resp.Status = jobAnalysis.Status
	resp.CreatedAt = jobAnalysis.CreatedAt

	if jobAnalysis.StartedAt.Valid {
		resp.StartedAt = &jobAnalysis.StartedAt.Time
	}

	if jobAnalysis.FinishedAt.Valid {
		resp.FinishedAt = &jobAnalysis.FinishedAt.Time
	}

	switch jobAnalysis.Status {
	case "queued", "running":
	case "done":
		var resultObject map[string]json.RawMessage
		if !jobAnalysis.ScoreSource.Valid || strings.TrimSpace(jobAnalysis.ScoreSource.String) == "" ||
			json.Unmarshal(jobAnalysis.Result, &resultObject) != nil || resultObject == nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Сохранённый результат анализа некорректен", "")
			return
		}
		resp.Result = jobAnalysis.Result
		resp.ScoreSource = jobAnalysis.ScoreSource.String
		resp.VacancyText = jobAnalysis.VacancyText

	case "failed":
		if !jobAnalysis.ErrorCode.Valid || strings.TrimSpace(jobAnalysis.ErrorCode.String) == "" ||
			!jobAnalysis.ErrorMessage.Valid || strings.TrimSpace(jobAnalysis.ErrorMessage.String) == "" ||
			strings.TrimSpace(jobAnalysis.RequestID) == "" {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Сохранённая ошибка анализа некорректна", "")
			return
		}
		resp.Error = &APIError{
			Code:      jobAnalysis.ErrorCode.String,
			Message:   jobAnalysis.ErrorMessage.String,
			Field:     jobAnalysis.ErrorField.String,
			RequestID: jobAnalysis.RequestID,
		}

	default:
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось определить состояние задачи", "")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}
