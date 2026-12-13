package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestListAnalysesRequiresSessionAndUsesCurrentOwner(t *testing.T) {
	app, mock := newTestApp(t)
	handler := app.Routes()

	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/api/v1/analyses", nil))
	checkAPIError(t, anonymous, http.StatusUnauthorized, "unauthorized")

	token, err := app.Sessions.Create("7", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	mock.ExpectQuery(listAnalysesQuery).WithArgs("7", 11).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "vacancy_text", "created_at", "score_source", "result"}).
			AddRow(int64(42), "Backend developer", now, "stub-v1", []byte(`{"score":0}`)))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/analyses?user_id=9", nil)
	req.AddCookie(&http.Cookie{Name: "edu_session", Value: token})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected response: %d %v %s", recorder.Code, recorder.Header(), recorder.Body.String())
	}

	var body analysisHistoryPage
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.NextCursor != nil || len(body.Items) != 1 || body.Items[0].AnalysisID != "42" ||
		body.Items[0].VacancyText != "Backend developer" || string(body.Items[0].Result) != `{"score":0}` {
		t.Fatalf("unexpected history: %+v", body)
	}
}

func TestListAnalysesCursorUsesLastReturnedRow(t *testing.T) {
	app, mock := newTestApp(t)
	token, err := app.Sessions.Create("7", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "edu_session", Value: token}
	now := time.Now().UTC().Truncate(time.Microsecond)
	columns := []string{"job_id", "vacancy_text", "created_at", "score_source", "result"}
	firstRows := sqlmock.NewRows(columns)
	for id := int64(42); id >= 32; id-- {
		firstRows.AddRow(id, "Vacancy", now, "stub-v1", []byte(`{"score":0}`))
	}

	mock.ExpectQuery(listAnalysesQuery).WithArgs("7", 11).WillReturnRows(firstRows)
	first := authHTTPRequest(app, http.MethodGet, "/api/v1/analyses", "", cookie)
	var page analysisHistoryPage
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil || first.Code != http.StatusOK ||
		len(page.Items) != 10 || page.Items[9].AnalysisID != "33" || page.NextCursor == nil {
		t.Fatalf("first page: %d %s (%v)", first.Code, first.Body.String(), err)
	}

	mock.ExpectQuery(listAnalysesAfterQuery).WithArgs("7", now, int64(33), 11).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(int64(32), "Vacancy", now, "stub-v1", []byte(`{"score":0}`)))
	next := authHTTPRequest(app, http.MethodGet, "/api/v1/analyses?cursor="+*page.NextCursor, "", cookie)
	var tail analysisHistoryPage
	if err := json.Unmarshal(next.Body.Bytes(), &tail); err != nil || next.Code != http.StatusOK ||
		len(tail.Items) != 1 || tail.Items[0].AnalysisID != "32" || tail.NextCursor != nil {
		t.Fatalf("last page: %d %s (%v)", next.Code, next.Body.String(), err)
	}
}

func TestListAnalysesRejectsInvalidCursor(t *testing.T) {
	app, _ := newTestApp(t)
	token, err := app.Sessions.Create("7", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "edu_session", Value: token}

	for _, query := range []string{"cursor=", "cursor=bad!", "cursor=a&cursor=b", "cursor=" + strings.Repeat("x", 257)} {
		w := authHTTPRequest(app, http.MethodGet, "/api/v1/analyses?"+query, "", cookie)
		checkAPIError(t, w, http.StatusBadRequest, "bad_request")
		checkAPIErrorField(t, w, "cursor")
	}
}
