package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

var ErrSessionInvalid = errors.New("invalid session")
var ErrSessionExpired = errors.New("session expired")

type session struct {
	UserID  string
	Expires time.Time
}

type Sessions struct {
	mu     sync.Mutex
	values map[string]session
}

type APIError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Field     string `json:"field,omitempty"`
	RequestID string `json:"request_id"`
}

type ErrorResponse struct {
	Error APIError `json:"error"`
}

func NewSessions() *Sessions {
	return &Sessions{
		values: make(map[string]session),
	}
}

func (s *Sessions) Create(userID string, ttl time.Duration) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	token := base64.RawURLEncoding.EncodeToString(raw)
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for key, entry := range s.values {
		if !entry.Expires.After(now) {
			delete(s.values, key)
		}
	}

	s.values[token] = session{
		UserID:  userID,
		Expires: now.Add(ttl),
	}

	return token, nil
}

func (s *Sessions) Lookup(token string) (string, bool) {
	userID, err := s.LookupWithError(token)
	return userID, err == nil
}

func (s *Sessions) LookupWithError(token string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	value, ok := s.values[token]
	if !ok {
		return "", ErrSessionInvalid
	}
	if !value.Expires.After(time.Now()) {
		delete(s.values, token)
		return "", ErrSessionExpired
	}

	return value.UserID, nil
}

func (s *Sessions) Delete(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, token)
}

func sessionCookie(value string, clear bool) *http.Cookie {
	age := int(ttl / time.Second)
	if clear {
		age = -1
	}

	return &http.Cookie{
		Name:     "edu_session",
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   false,
		MaxAge:   age,
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		status = http.StatusInternalServerError
		body, _ = json.Marshal(ErrorResponse{
			Error: APIError{
				Code:      "internal_error",
				Message:   "Не удалось подготовить ответ сервера",
				RequestID: w.Header().Get("X-Request-ID"),
			},
		})
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code string, message string, field string) {
	id := requestIDFromContext(r.Context())

	errApi := APIError{
		Code:      code,
		Message:   message,
		Field:     field,
		RequestID: id,
	}

	errResp := ErrorResponse{
		Error: errApi,
	}

	writeJSON(w, status, errResp)
}
