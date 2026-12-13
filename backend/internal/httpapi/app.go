package httpapi

import (
	"database/sql"

	"edu.local/backend/internal/analysis"
	"edu.local/backend/internal/auth"
	"edu.local/backend/internal/document"
)

type App struct {
	DB           *sql.DB
	Sessions     *auth.Sessions
	LoginLimiter *auth.LoginLimiter
	UploadDir    string
	Analysis     *analysis.Service
	Vacancies    VacancyProvider
	Extractor    *document.Extractor
	CORSOrigins  string
}
