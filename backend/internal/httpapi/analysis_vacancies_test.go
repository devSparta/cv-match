package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type vacancyProviderFunc func(context.Context, VacancyQuery) (VacancyPage, error)

func (list vacancyProviderFunc) ListVacancies(ctx context.Context, query VacancyQuery) (VacancyPage, error) {
	return list(ctx, query)
}

func TestListAnalysisVacanciesAccess(t *testing.T) {
	app, mock := newTestApp(t)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/analyses/42/vacancies", nil)
	response := httptest.NewRecorder()
	app.Routes().ServeHTTP(response, request)
	checkAPIError(t, response, http.StatusUnauthorized, "unauthorized")

	values := analysisStatusValues("done")
	values[1] = int64(8)
	expectAnalysisStatusJob(mock, values)

	request.AddCookie(analysisStatusCookie(t, app, time.Hour))
	response = httptest.NewRecorder()
	app.Routes().ServeHTTP(response, request)
	checkAPIError(t, response, http.StatusForbidden, "forbidden")
}

func TestListAnalysisVacanciesPages(t *testing.T) {
	app, mock := newTestApp(t)
	cookie := analysisStatusCookie(t, app, time.Hour)
	request := func(query string) *httptest.ResponseRecorder {
		t.Helper()
		expectAnalysisStatusJob(mock, analysisStatusValues("done"))
		expectAnalysisStatusResume(mock, 7, time.Now().Add(time.Hour))

		r := httptest.NewRequest(http.MethodGet, "/api/v1/analyses/42/vacancies"+query, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		app.Routes().ServeHTTP(w, r)
		return w
	}

	w := request("")
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected disabled response: %d %q", w.Code, w.Body.String())
	}

	next := "rank+id"
	app.Vacancies = vacancyProviderFunc(func(ctx context.Context, query VacancyQuery) (VacancyPage, error) {
		if query.ResumeID != 12 || query.Limit != 10 || query.VacancyText != "private vacancy" {
			t.Fatalf("unexpected query: %+v", query)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("vacancy provider must have a deadline")
		}

		switch query.Cursor {
		case "":
			return VacancyPage{
				Items:      []Vacancy{{ID: "one", Title: "Go Developer", URL: "https://example.invalid/jobs/one", Score: 92}},
				NextCursor: &next,
			}, nil
		case next:
			return VacancyPage{}, nil
		default:
			return VacancyPage{}, errors.New("provider unavailable")
		}
	})

	w = request("")
	var page VacancyPage
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil ||
		len(page.Items) != 1 || page.Items[0].ID != "one" || page.NextCursor == nil || *page.NextCursor != next {
		t.Fatalf("unexpected first page: %d %q", w.Code, w.Body.String())
	}

	w = request("?cursor=rank%2Bid")
	if w.Code != http.StatusOK || w.Body.String() != `{"items":[],"next_cursor":null}` {
		t.Fatalf("unexpected final page: %d %q", w.Code, w.Body.String())
	}

	checkAPIError(t, request("?cursor=bad"), http.StatusBadGateway, "vacancies_unavailable")
	checkAPIError(t, request("?cursor=one&cursor=two"), http.StatusBadRequest, "bad_request")
}
