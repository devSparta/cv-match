package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"
)

const analysisHistoryPageSize = 10

const analysisHistorySelect = `SELECT j.job_id, j.vacancy_text, j.created_at, j.score_source, j.result
	FROM analysis_jobs j
	JOIN resumes r ON r.resume_id = j.resume_id AND r.user_id = j.user_id
	WHERE j.user_id = $1 AND j.status = 'done' AND r.expires_at > now()`

const analysisHistoryOrder = ` ORDER BY j.created_at DESC, j.job_id DESC`

const listAnalysesQuery = analysisHistorySelect + analysisHistoryOrder + ` LIMIT $2`
const listAnalysesAfterQuery = analysisHistorySelect +
	` AND (j.created_at, j.job_id) < ($2, $3)` + analysisHistoryOrder + ` LIMIT $4`

var errInvalidHistoryCursor = errors.New("invalid analysis history cursor")

type analysisHistoryCursor struct {
	CreatedAt time.Time `json:"created_at"`
	JobID     int64     `json:"job_id"`
}

type analysisHistoryItem struct {
	AnalysisID  string          `json:"analysis_id"`
	VacancyText string          `json:"vacancy_text"`
	CreatedAt   time.Time       `json:"created_at"`
	ScoreSource string          `json:"score_source"`
	Result      json.RawMessage `json:"result"`
}

type analysisHistoryPage struct {
	Items      []analysisHistoryItem `json:"items"`
	NextCursor *string               `json:"next_cursor"`
}

func (app *App) listAnalyses(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	var cursor *analysisHistoryCursor
	if values, present := r.URL.Query()["cursor"]; present {
		if len(values) != 1 {
			writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный курсор истории", "cursor")
			return
		}

		var err error
		cursor, err = decodeHistoryCursor(values[0])
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный курсор истории", "cursor")
			return
		}
	}

	page, err := app.readAnalysisHistory(r.Context(), userID, cursor)
	if err != nil {
		log.Printf("list analyses request_id=%s: %v", requestIDFromContext(r.Context()), err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось загрузить историю", "")
		return
	}

	writeJSON(w, http.StatusOK, page)
}

func (app *App) readAnalysisHistory(ctx context.Context, userID string, cursor *analysisHistoryCursor) (analysisHistoryPage, error) {
	limit := analysisHistoryPageSize + 1
	query := listAnalysesQuery
	args := []any{userID, limit}

	if cursor != nil {
		query = listAnalysesAfterQuery
		args = []any{userID, cursor.CreatedAt, cursor.JobID, limit}
	}

	rows, err := app.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return analysisHistoryPage{}, err
	}
	defer rows.Close()

	page := analysisHistoryPage{Items: make([]analysisHistoryItem, 0, analysisHistoryPageSize)}
	var last analysisHistoryCursor
	for rows.Next() {
		if len(page.Items) == analysisHistoryPageSize {
			next, err := encodeHistoryCursor(last)
			if err != nil {
				return analysisHistoryPage{}, err
			}

			page.NextCursor = &next
			break
		}

		var item analysisHistoryItem
		var jobID int64
		var result []byte
		err := rows.Scan(&jobID, &item.VacancyText, &item.CreatedAt, &item.ScoreSource, &result)
		if err != nil {
			return analysisHistoryPage{}, err
		}

		item.AnalysisID = strconv.FormatInt(jobID, 10)
		item.Result = result
		page.Items = append(page.Items, item)
		last = analysisHistoryCursor{CreatedAt: item.CreatedAt.UTC(), JobID: jobID}
	}

	return page, rows.Err()
}

func encodeHistoryCursor(cursor analysisHistoryCursor) (string, error) {
	body, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(body), nil
}

func decodeHistoryCursor(value string) (*analysisHistoryCursor, error) {
	if value == "" || len(value) > 256 {
		return nil, errInvalidHistoryCursor
	}

	body, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, errInvalidHistoryCursor
	}

	var cursor analysisHistoryCursor
	if err := json.Unmarshal(body, &cursor); err != nil || cursor.CreatedAt.IsZero() || cursor.JobID <= 0 {
		return nil, errInvalidHistoryCursor
	}

	return &cursor, nil
}
