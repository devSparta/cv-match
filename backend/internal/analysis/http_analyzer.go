package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"edu.local/backend/internal/requestid"
)

const (
	maxScoreResponseBytes = 16 * 1024
	maxScoreAttempts      = 3
	scoreRetryBaseDelay   = 200 * time.Millisecond
	scoreRetryJitter      = 50 * time.Millisecond
)

var errInvalidScoreResponse = errors.New("invalid score response")
var errIncompleteScoreResponse = errors.New("incomplete score response")
var errScoreUnavailable = errors.New("score service unavailable")
var errRetryableScoreResponse = errors.New("retryable score response")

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

func (a *HTTPAnalyzer) analyzeOnce(ctx context.Context, resumeText, vacancyText string) (AnalysisResult, error) {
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

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return AnalysisResult{}, fmt.Errorf("%w: %w (HTTP %d)", errScoreUnavailable, errRetryableScoreResponse, response.StatusCode)
	default:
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
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	if len(fields) == 0 {
		return AnalysisResult{}, errIncompleteScoreResponse
	}

	rawScore, hasScore := fields["score"]
	if !hasScore || len(fields) != 1 {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	var score *int
	if err := json.Unmarshal(rawScore, &score); err != nil {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	if score == nil {
		return AnalysisResult{}, errIncompleteScoreResponse
	}

	if *score < 0 || *score > 100 {
		return AnalysisResult{}, errInvalidScoreResponse
	}

	return AnalysisResult{
		Score: *score,
	}, nil
}

func (a *HTTPAnalyzer) Analyze(ctx context.Context, resumeText, vacancyText string) (AnalysisResult, error) {
	ctx, cancel := context.WithTimeout(ctx, a.client.Timeout)
	defer cancel()

	delay := scoreRetryBaseDelay
	for attempt := 1; ; attempt++ {
		result, err := a.analyzeOnce(ctx, resumeText, vacancyText)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return AnalysisResult{}, ctxErr
		}
		if err == nil || !canRetryScoreCall(err) {
			return result, err
		}
		if attempt == maxScoreAttempts {
			return AnalysisResult{}, fmt.Errorf("%w: attempts: %d", err, attempt)
		}

		jitter := time.Duration(rand.Int64N(int64(scoreRetryJitter) + 1))
		select {
		case <-ctx.Done():
			return AnalysisResult{}, ctx.Err()
		case <-time.After(delay + jitter):
		}

		delay *= 2
	}
}

func canRetryScoreCall(err error) bool {
	if errors.Is(err, errRetryableScoreResponse) {
		return true
	}

	var networkErr *net.OpError
	return errors.As(err, &networkErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
