package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"edu.local/backend/internal/requestid"
)

const maxScoreResponseBytes = 16 * 1024

var errInvalidScoreResponse = errors.New("invalid score response")
var errScoreUnavailable = errors.New("score service unavailable")

type HTTPAnalyzer struct {
	endpoint string
	source   string
	client   *http.Client
}

func NewHTTPAnalyzer(baseURL, timeoutSetting, source string) (*HTTPAnalyzer, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil, errors.New("DS_BASE_URL must be an HTTP base URL without credentials, query, or fragment")
	}

	timeout := 3 * time.Second
	if timeoutSetting = strings.TrimSpace(timeoutSetting); timeoutSetting != "" {
		timeout, err = time.ParseDuration(timeoutSetting)
		if err != nil || timeout <= 0 {
			return nil, errors.New("DS_TIMEOUT must be a positive Go duration, for example 3s")
		}
	}

	if source = strings.TrimSpace(source); source == "" {
		return nil, errors.New("SCORE_SOURCE must identify the score provider")
	}

	return &HTTPAnalyzer{
		endpoint: base.JoinPath("score").String(),
		source:   source,
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (a *HTTPAnalyzer) Source() string {
	return a.source
}

func (a *HTTPAnalyzer) Analyze(ctx context.Context, resumeText, vacancyText string) (AnalysisResult, error) {
	body, err := json.Marshal(struct {
		ResumeText  string `json:"resume_text"`
		VacancyText string `json:"vacancy_text"`
	}{
		ResumeText:  resumeText,
		VacancyText: vacancyText,
	})
	if err != nil {
		return AnalysisResult{}, fmt.Errorf("encode score request: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return AnalysisResult{}, fmt.Errorf("build score request: %w", err)
	}

	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if id := requestid.FromContext(ctx); id != "" {
		request.Header.Set("X-Request-ID", id)
	}

	response, err := a.client.Do(request)
	if err != nil {
		return AnalysisResult{}, errors.Join(errScoreUnavailable, err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return AnalysisResult{}, fmt.Errorf("%w: HTTP %d", errScoreUnavailable, response.StatusCode)
	}

	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	raw, err := io.ReadAll(io.LimitReader(response.Body, maxScoreResponseBytes+1))
	if err != nil {
		return AnalysisResult{}, errors.Join(errScoreUnavailable, err)
	}

	if len(raw) > maxScoreResponseBytes {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 1 {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	var score *int
	if err := json.Unmarshal(fields["score"], &score); err != nil || score == nil || *score < 0 || *score > 100 {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	return AnalysisResult{
		Score: *score,
	}, nil
}
