package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

const listAnalysesQuery = `SELECT j.job_id, j.vacancy_text, j.created_at, j.score_source, j.result
	FROM analysis_jobs j
	JOIN resumes r ON r.resume_id = j.resume_id AND r.user_id = j.user_id
	WHERE j.user_id = $1 AND j.status = 'done' AND r.expires_at > now()
	ORDER BY j.created_at DESC, j.job_id DESC
	LIMIT 50`

type analysisHistoryItem struct {
	AnalysisID  string          `json:"analysis_id"`
	VacancyText string          `json:"vacancy_text"`
	CreatedAt   time.Time       `json:"created_at"`
	ScoreSource string          `json:"score_source"`
	Result      json.RawMessage `json:"result"`
}

func (app *App) listAnalyses(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	items, err := app.readAnalysisHistory(r, userID)
	if err != nil {
		log.Printf("list analyses request_id=%s: %v", requestIDFromContext(r.Context()), err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось загрузить историю", "")
		return
	}

	writeJSON(w, http.StatusOK, map[string][]analysisHistoryItem{"items": items})
}

func (app *App) readAnalysisHistory(r *http.Request, userID string) ([]analysisHistoryItem, error) {
	rows, err := app.DB.QueryContext(r.Context(), listAnalysesQuery, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]analysisHistoryItem, 0)
	for rows.Next() {
		var item analysisHistoryItem
		var result []byte
		err := rows.Scan(&item.AnalysisID, &item.VacancyText, &item.CreatedAt, &item.ScoreSource, &result)
		if err != nil {
			return nil, err
		}

		item.Result = result
		items = append(items, item)
	}

	return items, rows.Err()
}
