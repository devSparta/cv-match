package httpapi

import (
	"context"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"edu.local/backend/internal/requestid"
)

func checkRequestID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()

	id := w.Header().Get("X-Request-ID")
	if id == "" {
		t.Fatal("X-Request-ID is missing")
	}
	raw, err := hex.DecodeString(id)
	if err != nil || len(raw) != 16 {
		t.Fatalf("request ID must contain 16 bytes encoded as hex: %q", id)
	}
	return id
}

func TestWithRequestID(t *testing.T) {
	for _, status := range []int{
		http.StatusOK,
		http.StatusNoContent,
		http.StatusUnauthorized,
		http.StatusNotFound,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			contextID := ""
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				contextID = requestIDFromContext(r.Context())
				if contextID == "" || w.Header().Get("X-Request-ID") != contextID {
					t.Fatal("ID must be available before the next handler writes a response")
				}
				if r.Method != http.MethodPost || r.URL.Path != "/test" ||
					r.Header.Get("X-Test") != "original" {
					t.Fatal("request metadata changed")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != "payload" {
					t.Fatal("request body changed:", err)
				}
				w.Header().Set("X-Handler", "called")
				w.WriteHeader(status)
				if status != http.StatusNoContent {
					_, _ = io.WriteString(w, "handler response")
				}
			})

			r := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("payload"))
			r.Header.Set("X-Test", "original")
			w := httptest.NewRecorder()
			withRequestID(next).ServeHTTP(w, r)

			if calls != 1 || w.Code != status || w.Header().Get("X-Handler") != "called" {
				t.Fatal("next handler response was not preserved")
			}
			if checkRequestID(t, w) != contextID {
				t.Fatal("context ID must match response header")
			}
			if status == http.StatusNoContent {
				if w.Body.Len() != 0 {
					t.Fatal("204 response body must remain empty")
				}
			} else if w.Body.String() != "handler response" {
				t.Fatal("response body changed")
			}
		})
	}
}

func TestWithRequestIDUniquePerRequest(t *testing.T) {
	seen := make(map[string]bool)
	handler := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := requestIDFromContext(r.Context())
		if seen[id] {
			t.Fatal("request ID was reused")
		}
		seen[id] = true
		w.WriteHeader(http.StatusNoContent)
	}))

	for i := 0; i < 10; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test", nil))
		if !seen[checkRequestID(t, w)] {
			t.Fatal("response header differs from the ID received by the handler")
		}
	}
}

func TestWithRequestIDPreservesContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	key := ctxKey("existing-test-value")
	ctx = context.WithValue(ctx, key, "original")
	r := httptest.NewRequest(http.MethodGet, "/test", nil).WithContext(ctx)
	w := httptest.NewRecorder()

	handler := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(key) != "original" {
			t.Fatal("parent context values were lost")
		}
		cancel()
		if r.Context().Err() != context.Canceled {
			t.Fatal("parent context cancellation was lost")
		}
		if requestIDFromContext(r.Context()) == "" {
			t.Fatal("request ID is missing")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	handler.ServeHTTP(w, r)
	checkRequestID(t, w)
}

func TestWithRequestIDGeneratesOwnID(t *testing.T) {
	ctx := requestid.WithContext(context.Background(), "old-context-id")
	r := httptest.NewRequest(http.MethodGet, "/test", nil).WithContext(ctx)
	r.Header.Set("X-Request-ID", "client-supplied-id")
	w := httptest.NewRecorder()
	contextID := ""

	handler := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contextID = requestIDFromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	handler.ServeHTTP(w, r)
	id := checkRequestID(t, w)
	if id == "client-supplied-id" || id == "old-context-id" || id != contextID {
		t.Fatal("middleware must generate a new ID and expose the same value in context and response")
	}
	if requestIDFromContext(ctx) != "old-context-id" {
		t.Fatal("original context was modified")
	}
}

func TestRequestIDFromContext(t *testing.T) {
	for _, test := range []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"missing ID", context.Background(), ""},
		{"stored ID", requestid.WithContext(context.Background(), "request-123"), "request-123"},
		{"wrong value type", context.WithValue(context.Background(), ctxKey("request_id"), 123), ""},
		{"ordinary string key", context.WithValue(context.Background(), "request_id", "unrelated"), ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := requestIDFromContext(test.ctx); got != test.want {
				t.Fatalf("request ID: got %q, want %q", got, test.want)
			}
		})
	}
}
