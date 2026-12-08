package httpapi

import (
	"encoding/json"
	"net/http"
	"time"
)

type APIError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Field     string `json:"field,omitempty"`
	RequestID string `json:"request_id"`
}

type ErrorResponse struct {
	Error APIError `json:"error"`
}

func sessionCookie(value string, clear bool) *http.Cookie {
	return authCookie("edu_session", value, "/", time.Now().Add(ttlAccess), clear)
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
