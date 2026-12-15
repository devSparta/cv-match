package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORSRoutes(t *testing.T) {
	const allowedOrigin = "http://localhost:5173"
	const otherOrigin = "https://other.example"

	app, _ := newTestApp(t)
	app.CORSOrigins = "http://127.0.0.1:5173, http://localhost:5173,"
	handler := app.Routes()

	for _, test := range []struct {
		name        string
		method      string
		origin      string
		nextMethod  string
		nextHeaders []string
		status      int
		allowOrigin string
	}{
		{name: "plain protected request", method: http.MethodGet, status: http.StatusUnauthorized},
		{name: "allowed origin still needs a session", method: http.MethodGet, origin: allowedOrigin, status: http.StatusUnauthorized, allowOrigin: allowedOrigin},
		{name: "ordinary request from other origin", method: http.MethodGet, origin: otherOrigin, status: http.StatusUnauthorized},
		{name: "ordinary options still routed", method: http.MethodOptions, origin: allowedOrigin, status: http.StatusMethodNotAllowed, allowOrigin: allowedOrigin},
		{name: "allowed JSON preflight", method: http.MethodOptions, origin: allowedOrigin, nextMethod: http.MethodPost, nextHeaders: []string{"content-type, x-request-id"}, status: http.StatusNoContent, allowOrigin: allowedOrigin},
		{name: "allowed preflight without extra headers", method: http.MethodOptions, origin: allowedOrigin, nextMethod: http.MethodGet, status: http.StatusNoContent, allowOrigin: allowedOrigin},
		{name: "other origin", method: http.MethodOptions, origin: otherOrigin, nextMethod: http.MethodPost, status: http.StatusForbidden},
		{name: "disallowed method", method: http.MethodOptions, origin: allowedOrigin, nextMethod: http.MethodPut, status: http.StatusForbidden},
		{name: "disallowed header", method: http.MethodOptions, origin: allowedOrigin, nextMethod: http.MethodPost, nextHeaders: []string{"Content-Type", "X-Other"}, status: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest(test.method, "/api/v1/analyses", nil)
			if test.origin != "" {
				r.Header.Set("Origin", test.origin)
			}
			if test.nextMethod != "" {
				r.Header.Set("Access-Control-Request-Method", test.nextMethod)
			}
			for _, value := range test.nextHeaders {
				r.Header.Add("Access-Control-Request-Headers", value)
			}

			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)

			if w.Code != test.status {
				t.Fatalf("status = %d, want %d", w.Code, test.status)
			}
			if origin := w.Header().Get("Access-Control-Allow-Origin"); origin != test.allowOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", origin, test.allowOrigin)
			}
			if w.Header().Get("Vary") != "Origin" || w.Header().Get("X-Request-ID") == "" {
				t.Errorf("missing Vary or request ID: %v", w.Header())
			}
			if test.method == http.MethodGet && test.allowOrigin != "" &&
				w.Header().Get("Access-Control-Expose-Headers") != "X-Request-ID" {
				t.Errorf("response must expose X-Request-ID: %v", w.Header())
			}
			if test.status == http.StatusNoContent {
				if w.Body.Len() != 0 ||
					w.Header().Get("Access-Control-Allow-Credentials") != "true" ||
					w.Header().Get("Access-Control-Allow-Methods") != "GET, POST, DELETE" ||
					w.Header().Get("Access-Control-Allow-Headers") != "Content-Type, X-Request-ID" {
					t.Errorf("unexpected preflight response: headers=%v body=%q", w.Header(), w.Body.String())
				}
			}
		})
	}
}
