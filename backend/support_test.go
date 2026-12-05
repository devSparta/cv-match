package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSessionLifecycle(t *testing.T) {
	s := NewSessions()
	token, err := s.Create("1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := s.Lookup(token); !ok || id != "1" {
		t.Fatal("session missing")
	}
	s.Delete(token)
	if _, ok := s.Lookup(token); ok {
		t.Fatal("revoked session accepted")
	}
	expired, err := s.Create("1", -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Lookup(expired); ok {
		t.Fatal("expired session accepted")
	}
}

func TestWriteErrorFormat(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		code    string
		message string
		field   string
	}{
		{"field error", http.StatusBadRequest, "bad_request", "Некорректный ID резюме", "resume_id"},
		{"general error", http.StatusInternalServerError, "internal_error", "Ошибка сервера", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				writeError(w, r, test.status, test.code, test.message, test.field)
			}
			w := makeTestRequest(handler, http.MethodGet, "/test-error", "", nil)
			checkAPIError(t, w, test.status, test.code)
			checkAPIErrorField(t, w, test.field)

			var body struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Message != test.message {
				t.Fatalf("message: got %q, want %q", body.Error.Message, test.message)
			}
		})
	}
}

func TestWriteJSONSerializationError(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"invalid": make(chan int)})
	}
	w := makeTestRequest(handler, http.MethodGet, "/test-error", "", nil)
	checkAPIError(t, w, http.StatusInternalServerError, "internal_error")
	checkAPIErrorField(t, w, "")
	if strings.Contains(w.Body.String(), "chan") || strings.Contains(w.Body.String(), "invalid") {
		t.Fatal("serialization failure must not expose internal data")
	}
}
