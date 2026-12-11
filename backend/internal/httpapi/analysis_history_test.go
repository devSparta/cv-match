package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	mock.ExpectQuery(listAnalysesQuery).WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "vacancy_text", "created_at", "score_source", "result"}).
			AddRow(int64(42), "Backend developer", now, "stub-v1", []byte(`{"score":0}`)))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/analyses?user_id=9", nil)
	req.AddCookie(&http.Cookie{Name: "edu_session", Value: token})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected response: %d %v %s", recorder.Code, recorder.Header(), recorder.Body.String())
	}

	var body struct {
		Items []analysisHistoryItem `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 1 || body.Items[0].AnalysisID != "42" ||
		body.Items[0].VacancyText != "Backend developer" || string(body.Items[0].Result) != `{"score":0}` {
		t.Fatalf("unexpected history: %+v", body)
	}
}
