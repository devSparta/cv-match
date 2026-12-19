package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"edu.local/backend/internal/requestid"
)

func TestHTTPAnalyzerSendsTextsAndRequestID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/score" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Request-ID") != "original-analysis-request" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request headers: %v", r.Header)
		}

		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
			len(body) != 2 || body["resume_text"] != "Опыт Go" || body["vacancy_text"] != "Нужен Go" {
			t.Errorf("unexpected body: %v; %v", body, err)
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, `{"score":0}`)
	}))
	defer server.Close()

	analyzer, err := NewHTTPAnalyzer(server.URL+"/v1/", "3s", "score-v1")
	if err != nil {
		t.Fatal(err)
	}

	ctx := requestid.WithContext(context.Background(), "original-analysis-request")
	result, err := analyzer.Analyze(ctx, "Опыт Go", "Нужен Go")
	if err != nil || result.Score != 0 || analyzer.Source() != "score-v1" {
		t.Fatalf("unexpected result %+v, error %v, source %q", result, err, analyzer.Source())
	}
}

func TestHTTPAnalyzerRejectsInvalidResponses(t *testing.T) {
	for _, test := range []struct {
		name        string
		contentType string
		body        string
		status      int
		want        error
		attempts    int
	}{
		{"missing score", "application/json", `{}`, 200, errIncompleteScoreResponse, 1},
		{"null score", "application/json", `{"score":null}`, 200, errIncompleteScoreResponse, 1},
		{"null instead of an object", "application/json", `null`, 200, errInvalidScoreResponse, 1},
		{"unknown field instead of score", "application/json", `{"reason":""}`, 200, errInvalidScoreResponse, 1},
		{"string score", "application/json", `{"score":"66"}`, 200, errInvalidScoreResponse, 1},
		{"fractional score", "application/json", `{"score":66.5}`, 200, errInvalidScoreResponse, 1},
		{"out of range", "application/json", `{"score":101}`, 200, errInvalidScoreResponse, 1},
		{"trailing data", "application/json", `{"score":66}{}`, 200, errInvalidScoreResponse, 1},
		{"extra field", "application/json", `{"score":66,"reason":""}`, 200, errInvalidScoreResponse, 1},
		{"oversize", "application/json", `{"score":66}` + strings.Repeat(" ", maxScoreResponseBytes), 200, errInvalidScoreResponse, 1},
		{"wrong content type", "text/plain", `{"score":66}`, 200, errInvalidScoreResponse, 1},
		{"dependency failure", "application/json", `{"score":66}`, 503, errScoreUnavailable, 3},
		{"redirect", "application/json", `{"score":66}`, 307, errScoreUnavailable, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			var attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				if r.URL.Path != "/score" {
					t.Errorf("followed a redirect to %s", r.URL.Path)
				}
				w.Header().Set("Location", "/elsewhere")
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()

			analyzer, err := NewHTTPAnalyzer(server.URL, "", "score-v1")
			if err != nil {
				t.Fatal(err)
			}

			_, err = analyzer.Analyze(context.Background(), "Go", "Go")
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			if got := int(attempts.Load()); got != test.attempts {
				t.Fatalf("got %d attempts, want %d", got, test.attempts)
			}
		})
	}
}

func TestHTTPAnalyzerTimeoutAndStoppedService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"score":`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	analyzer, err := NewHTTPAnalyzer(server.URL, "100ms", "score-v1")
	if err != nil {
		t.Fatal(err)
	}

	_, err = analyzer.Analyze(context.Background(), "Go", "Go")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want deadline exceeded", err)
	}

	server.Close()

	analyzer, err = NewHTTPAnalyzer(server.URL, "2s", "score-v1")
	if err != nil {
		t.Fatal(err)
	}

	_, err = analyzer.Analyze(context.Background(), "Go", "Go")
	if !errors.Is(err, errScoreUnavailable) {
		t.Fatalf("got %v, want unavailable service", err)
	}
}

func TestHTTPAnalyzerRetriesWithSameRequestIDAndBody(t *testing.T) {
	const id = "original-analysis-request"
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Request-ID"); got != id {
			t.Errorf("got request ID %q, want %q", got, id)
		}

		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
			payload["resume_text"] != "Go" || payload["vacancy_text"] != "Go and PostgreSQL" {
			t.Errorf("unexpected payload %v: %v", payload, err)
		}

		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"score":66}`)
	}))
	defer server.Close()

	analyzer, err := NewHTTPAnalyzer(server.URL, "2s", "score-v1")
	if err != nil {
		t.Fatal(err)
	}

	ctx := requestid.WithContext(context.Background(), id)
	result, err := analyzer.Analyze(ctx, "Go", "Go and PostgreSQL")
	if err != nil || result.Score != 66 || attempts.Load() != 2 {
		t.Fatalf("got result %+v, error %v and %d attempts, want score 66 on second attempt", result, err, attempts.Load())
	}
}

func TestHTTPAnalyzerTimeoutIncludesRetryPause(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	analyzer, err := NewHTTPAnalyzer(server.URL, "100ms", "score-v1")
	if err != nil {
		t.Fatal(err)
	}

	_, err = analyzer.Analyze(context.Background(), "Go", "Go")
	if !errors.Is(err, context.DeadlineExceeded) || attempts.Load() != 1 {
		t.Fatalf("got error %v and %d attempts, want deadline exceeded before retry", err, attempts.Load())
	}
}
