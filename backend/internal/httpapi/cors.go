package httpapi

import (
	"net/http"
	"slices"
	"strings"
)

func (app *App) withCORS(next http.Handler) http.Handler {
	allowedOrigins := strings.Split(app.CORSOrigins, ",")
	for i := range allowedOrigins {
		allowedOrigins[i] = strings.TrimSpace(allowedOrigins[i])
	}

	allowedMethods := []string{http.MethodGet, http.MethodPost, http.MethodDelete}
	allowedMethodsHeader := strings.Join(allowedMethods, ", ")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := w.Header()
		headers.Add("Vary", "Origin")

		origin := r.Header.Get("Origin")
		requestMethod := r.Header.Get("Access-Control-Request-Method")
		originAllowed := origin != "" && slices.Contains(allowedOrigins, origin)
		isPreflight := r.Method == http.MethodOptions && origin != "" && requestMethod != ""

		if isPreflight {
			headers.Add("Vary", "Access-Control-Request-Method")
			headers.Add("Vary", "Access-Control-Request-Headers")

			if !originAllowed || !slices.Contains(allowedMethods, requestMethod) || !allowsCORSHeaders(r.Header) {
				writeError(w, r, http.StatusForbidden, "forbidden", "Предварительный запрос не разрешён", "")
				return
			}
		}

		if originAllowed {
			headers.Set("Access-Control-Allow-Origin", origin)
			headers.Set("Access-Control-Allow-Credentials", "true")
			headers.Set("Access-Control-Expose-Headers", "X-Request-ID")
		}

		if isPreflight {
			headers.Set("Access-Control-Allow-Methods", allowedMethodsHeader)
			headers.Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID")
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func allowsCORSHeaders(headers http.Header) bool {
	for _, line := range headers.Values("Access-Control-Request-Headers") {
		for _, name := range strings.Split(line, ",") {
			name = strings.TrimSpace(name)
			if name != "" && !(strings.EqualFold(name, "Content-Type") || strings.EqualFold(name, "X-Request-ID")) {
				return false
			}
		}
	}

	return true
}
