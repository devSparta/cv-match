package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"
)

func TestAnalysisFlow(t *testing.T) {
	ctx, client := newAnalysisFlow(t, "E2E_BASE_URL")
	jobID, statusPath := client.startControlAnalysis(t, ctx)
	state := client.waitForAnalysis(t, ctx, jobID, statusPath)
	if state.Status != "done" {
		t.Fatalf("job_id=%s failed: code=%q request_id=%q", jobID, state.Error.Code, state.Error.RequestID)
	}
	if state.Result.Score == nil {
		t.Fatal("completed analysis has no score")
	}
	if *state.Result.Score != 100 || strings.TrimSpace(state.ScoreSource) == "" {
		t.Fatalf("completed analysis: got score=%d source=%q, want score 100 and a source", *state.Result.Score, state.ScoreSource)
	}
}

func TestAnalysisUnavailable(t *testing.T) {
	// Point this variable at a separate local stack with ds stopped.
	ctx, client := newAnalysisFlow(t, "E2E_UNAVAILABLE_BASE_URL")
	jobID, statusPath := client.startControlAnalysis(t, ctx)
	state := client.waitForAnalysis(t, ctx, jobID, statusPath)
	if state.Status != "failed" || state.Error.Code != "analysis_unavailable" {
		t.Fatalf("job_id=%s: got status=%q code=%q, want failed with analysis_unavailable", jobID, state.Status, state.Error.Code)
	}
	if state.Error.RequestID != client.requestID {
		t.Fatalf("failed analysis: got request_id=%q, want %q", state.Error.RequestID, client.requestID)
	}
	if state.Result.Score != nil || state.ScoreSource != "" {
		t.Fatal("failed analysis returned a score or score source")
	}

	var history struct {
		Items []json.RawMessage `json:"items"`
	}
	client.request(t, ctx, http.MethodGet, "/api/v1/analyses", nil, http.StatusOK, &history)
	if history.Items == nil || len(history.Items) != 0 {
		t.Fatal("history must remain available and empty for the account with only a failed analysis")
	}
}

func newAnalysisFlow(t *testing.T, baseURLEnv string) (context.Context, flowClient) {
	t.Helper()
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv(baseURLEnv)), "/")
	if baseURL == "" {
		t.Skipf("set %s to run against a local CV Match stack", baseURLEnv)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	client := flowClient{
		baseURL: baseURL,
		http: &http.Client{
			Jar:     jar,
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}

	runID := uuid.NewV4().String()
	account := struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}{
		Email:    "e2e-" + runID + "@example.invalid",
		Password: "e2e-" + runID,
	}
	client.request(t, ctx, http.MethodPost, "/api/v1/auth/register", account, http.StatusCreated, nil)
	client.request(t, ctx, http.MethodPost, "/api/v1/auth/login", account, http.StatusOK, nil)

	var user struct {
		Email string `json:"email"`
	}
	client.request(t, ctx, http.MethodGet, "/api/v1/me", nil, http.StatusOK, &user)
	if user.Email != account.Email {
		t.Fatal("login did not establish a session for the test account")
	}

	client.requestID = runID
	return ctx, client
}

func (c flowClient) startControlAnalysis(t *testing.T, ctx context.Context) (string, string) {
	t.Helper()
	file := newResumeForm(t, "Go PostgreSQL")
	var uploaded struct {
		ID     string `json:"resume_id"`
		Status string `json:"status"`
	}
	c.request(t, ctx, http.MethodPost, "/api/v1/resumes", file, http.StatusCreated, &uploaded)
	if uploaded.ID == "" || uploaded.Status != "accepted" {
		t.Fatalf("upload: got resume_id=%q status=%q, want an accepted resume", uploaded.ID, uploaded.Status)
	}

	resumePath := "/api/v1/resumes/" + url.PathEscape(uploaded.ID)
	var parsed struct {
		ID     string `json:"resume_id"`
		Status string `json:"status"`
	}
	c.request(t, ctx, http.MethodPost, resumePath+"/parse", nil, http.StatusOK, &parsed)
	if parsed.ID != uploaded.ID || parsed.Status != "parsed" {
		t.Fatalf("parse: got resume_id=%q status=%q, want %q parsed", parsed.ID, parsed.Status, uploaded.ID)
	}

	start := struct {
		ResumeID    string `json:"resume_id"`
		VacancyText string `json:"vacancy_text"`
	}{
		ResumeID:    uploaded.ID,
		VacancyText: "Go PostgreSQL Docker",
	}
	var job struct {
		ID        string `json:"job_id"`
		Status    string `json:"status"`
		StatusURL string `json:"status_url"`
	}
	headers := c.request(t, ctx, http.MethodPost, "/api/v1/analyses", start, http.StatusAccepted, &job)
	if actual := headers.Get("X-Request-ID"); actual != c.requestID {
		t.Fatalf("start analysis: got X-Request-ID %q, want %q", actual, c.requestID)
	}
	statusPath := "/api/v1/analyses/" + url.PathEscape(job.ID)
	if job.ID == "" || (job.Status != "queued" && job.Status != "running") || job.StatusURL != statusPath {
		t.Fatalf("start analysis: unexpected job response %+v", job)
	}

	t.Logf("job_id=%s request_id=%s", job.ID, c.requestID)
	return job.ID, statusPath
}

type flowClient struct {
	baseURL   string
	http      *http.Client
	requestID string
}

type resumeForm struct {
	body        *bytes.Buffer
	contentType string
}

func newResumeForm(t *testing.T, text string) resumeForm {
	t.Helper()

	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "e2e-resume.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, text); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	return resumeForm{body: body, contentType: writer.FormDataContentType()}
}

func (c flowClient) request(t *testing.T, ctx context.Context, method, path string, payload any, wantStatus int, result any) http.Header {
	t.Helper()

	var body io.Reader
	var contentType string
	switch value := payload.(type) {
	case nil:
	case resumeForm:
		body = value.body
		contentType = value.contentType
	default:
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("%s %s: encode request: %v", method, path, err)
		}
		body = bytes.NewReader(data)
		contentType = "application/json"
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		t.Fatalf("%s %s: build request: %v", method, path, err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.requestID != "" {
		req.Header.Set("X-Request-ID", c.requestID)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != wantStatus {
		var failure struct {
			Error struct {
				Code      string `json:"code"`
				RequestID string `json:"request_id"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure)
		t.Fatalf("%s %s: HTTP %d, want %d (code=%q request_id=%q)", method, path,
			resp.StatusCode, wantStatus, failure.Error.Code, failure.Error.RequestID)
	}
	if result != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result); err != nil {
			t.Fatalf("%s %s: decode response: %v", method, path, err)
		}
	}

	return resp.Header
}

type analysisState struct {
	ID          string `json:"job_id"`
	Status      string `json:"status"`
	ScoreSource string `json:"score_source"`
	Result      struct {
		Score *int `json:"score"`
	} `json:"result"`
	Error struct {
		Code      string `json:"code"`
		RequestID string `json:"request_id"`
	} `json:"error"`
}

func (c flowClient) waitForAnalysis(t *testing.T, ctx context.Context, jobID, statusPath string) analysisState {
	t.Helper()

	for {
		var state analysisState
		c.request(t, ctx, http.MethodGet, statusPath, nil, http.StatusOK, &state)
		if state.ID != jobID {
			t.Fatalf("poll analysis: got job_id=%q, want %q", state.ID, jobID)
		}

		switch state.Status {
		case "done", "failed":
			return state
		case "queued", "running":
		default:
			t.Fatalf("poll analysis: unexpected status %q", state.Status)
		}

		select {
		case <-ctx.Done():
			t.Fatalf("job_id=%s did not finish in time (last status=%s): %v", jobID, state.Status, ctx.Err())
		case <-time.After(2 * time.Second):
		}
	}
}
