package analysis

import "database/sql"

type Service struct {
	DB       *sql.DB
	Analyzer Analyzer
}
