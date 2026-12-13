package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	vacancyPageSize    = 10
	maxVacancyCursor   = 256
	vacancyListTimeout = 5 * time.Second
)

type VacancyQuery struct {
	ResumeID    int64
	VacancyText string
	Cursor      string
	Limit       int
}

type Vacancy struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Score int    `json:"score"`
}

type VacancyPage struct {
	Items      []Vacancy `json:"items"`
	NextCursor *string   `json:"next_cursor"`
}

type VacancyProvider interface {
	ListVacancies(context.Context, VacancyQuery) (VacancyPage, error)
}

func (app *App) listAnalysisVacancies(w http.ResponseWriter, r *http.Request) {
	job, ok := app.readOwnedAnalysis(w, r)
	if !ok {
		return
	}

	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(values["cursor"]) > 1 || len(values.Get("cursor")) > maxVacancyCursor {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный курсор списка вакансий", "cursor")
		return
	}

	if app.Vacancies == nil || job.Status != "done" {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	cursor := values.Get("cursor")
	ctx, cancel := context.WithTimeout(r.Context(), vacancyListTimeout)
	defer cancel()

	page, err := app.Vacancies.ListVacancies(ctx, VacancyQuery{
		ResumeID:    job.ResumeID,
		VacancyText: job.VacancyText,
		Cursor:      cursor,
		Limit:       vacancyPageSize,
	})
	if err == nil {
		err = validateVacancyPage(page, cursor)
	}
	if err != nil {
		log.Printf("list analysis vacancies request_id=%s job_id=%s: %v", requestIDFromContext(r.Context()), job.JobID, err)
		writeError(w, r, http.StatusBadGateway, "vacancies_unavailable", "Не удалось загрузить подходящие вакансии. Попробуйте ещё раз", "")
		return
	}

	if page.Items == nil {
		page.Items = []Vacancy{}
	}

	writeJSON(w, http.StatusOK, page)
}

func validateVacancyPage(page VacancyPage, cursor string) error {
	if len(page.Items) > vacancyPageSize {
		return errors.New("vacancy page exceeded its limit")
	}
	if next := page.NextCursor; next != nil &&
		(strings.TrimSpace(*next) == "" || *next == cursor || len(*next) > maxVacancyCursor || len(page.Items) == 0) {
		return errors.New("invalid next vacancy cursor")
	}

	lastScore := 100
	for _, vacancy := range page.Items {
		link, err := url.Parse(vacancy.URL)
		if err != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil ||
			strings.TrimSpace(vacancy.ID) == "" || strings.TrimSpace(vacancy.Title) == "" ||
			vacancy.Score < 0 || vacancy.Score > lastScore {
			return errors.New("invalid or out-of-order vacancy")
		}

		lastScore = vacancy.Score
	}

	return nil
}
