package httpapi

import (
	"context"
	"net/http"
	"time"
)

func (app *App) Routes() http.Handler {
	mux := http.NewServeMux()
	protectedMux := http.NewServeMux()
	protectedHandler := app.withAuth(protectedMux)

	handleProtected := func(pattern string, handler http.HandlerFunc) {
		protectedMux.HandleFunc(pattern, handler)
		mux.Handle(pattern, protectedHandler)
	}

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()

		if app.DB.PingContext(ctx) != nil {
			writeError(w, r, 503, "not_ready", "Database unavailable", "")
			return
		}

		writeJSON(w, 200, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("POST /api/v1/auth/register", app.register)
	mux.HandleFunc("POST /api/v1/auth/login", app.login)
	mux.HandleFunc("POST /api/v1/auth/refresh", app.refresh)
	mux.HandleFunc("POST /api/v1/auth/logout", app.logout)

	handleProtected("GET /api/v1/me", app.me)
	handleProtected("POST /api/v1/resumes", app.uploadResume)
	handleProtected("GET /api/v1/resumes/{resume_id}", app.getResume)
	handleProtected("POST /api/v1/resumes/{resume_id}/parse", app.parseResume)
	handleProtected("GET /api/v1/resumes/{resume_id}/file", app.downloadResume)
	handleProtected("DELETE /api/v1/resumes/{resume_id}", app.deleteResume)
	handleProtected("POST /api/v1/analyses", app.startAnalysis)
	handleProtected("GET /api/v1/analyses", app.listAnalyses)
	handleProtected("GET /api/v1/analyses/{job_id}", app.getAnalysisStatus)
	handleProtected("GET /api/v1/analyses/{job_id}/vacancies", app.listAnalysisVacancies)

	return withRequestID(app.withCORS(withRoutingErrors(mux)))
}
