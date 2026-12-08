package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoutingErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/analyses/{job_id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"job_id": r.PathValue("job_id")})
	})
	mux.HandleFunc("POST /api/v1/analyses", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	for _, test := range []struct {
		method string
		path   string
		status int
		code   string
		allow  string
	}{
		{http.MethodGet, "/missing", 404, "not_found", ""},
		{http.MethodPost, "/api/v1/analyses/42", 405, "method_not_allowed", "GET, HEAD"},
		{http.MethodGet, "/api/v1/analyses", 405, "method_not_allowed", "POST"},
		{http.MethodOptions, "/api/v1/analyses/42", 405, "method_not_allowed", "GET, HEAD"},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			r := httptest.NewRequest(test.method, test.path, nil)
			w := httptest.NewRecorder()
			withRequestID(withRoutingErrors(mux)).ServeHTTP(w, r)
			checkAPIError(t, w, test.status, test.code)
			checkAPIErrorField(t, w, "")
			if w.Header().Get("Allow") != test.allow {
				t.Fatalf("Allow: got %q, want %q", w.Header().Get("Allow"), test.allow)
			}
		})
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/analyses/42", nil)
	w := httptest.NewRecorder()
	withRequestID(withRoutingErrors(mux)).ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != `{"job_id":"42"}` {
		t.Fatalf("matched handler or path value changed: %d %s", w.Code, w.Body.String())
	}
}

func TestRoutingRedirectAndHEAD(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /files/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte("file bytes"))
	})
	w := httptest.NewRecorder()
	withRequestID(withRoutingErrors(mux)).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/files", nil))
	baseline := httptest.NewRecorder()
	mux.ServeHTTP(baseline, httptest.NewRequest(http.MethodGet, "/files", nil))
	if w.Code != baseline.Code || w.Header().Get("Location") != baseline.Header().Get("Location") ||
		w.Body.String() != baseline.Body.String() {
		t.Fatalf("router redirect changed: %d %v", w.Code, w.Header())
	}
	server := httptest.NewServer(withRequestID(withRoutingErrors(mux)))
	defer server.Close()
	response, err := server.Client().Head(server.URL + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || len(body) != 0 || response.StatusCode != 404 ||
		response.Header.Get("Content-Type") != "application/json; charset=utf-8" ||
		response.Header.Get("X-Request-ID") == "" {
		t.Fatalf("HEAD error must have JSON headers and no body: %d %v %q %v", response.StatusCode, response.Header, body, err)
	}
}
