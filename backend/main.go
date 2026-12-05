package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

type App struct {
	DB           *sql.DB
	Sessions     *Sessions
	LoginLimiter *LoginLimiter
	UploadDir    string
	Analyzer     Analyzer
}

type User struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func CheckPassword(hash string, value string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(value)) == nil
}

func openDB() (*sql.DB, error) {
	config, err := pgx.ParseConfig("")
	if err != nil {
		return nil, fmt.Errorf("database configuration invalid")
	}

	config.Host = "db"
	config.Port = 5432
	config.User = os.Getenv("POSTGRES_USER")
	config.Password = os.Getenv("POSTGRES_PASSWORD")
	config.Database = os.Getenv("POSTGRES_DB")
	config.TLSConfig = nil
	config.Fallbacks = nil
	if config.User == "" || config.Password == "" || config.Database == "" {
		return nil, fmt.Errorf("required database configuration is missing")
	}

	db := stdlib.OpenDB(*config)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("database unavailable")
	}

	return db, nil
}

func seed(db *sql.DB) error {
	for _, email := range []string{
		"learner-a@example.invalid",
		"learner-b@example.invalid",
	} {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("interactive terminal required")
		}

		fmt.Printf("Set local training password for %s (12–72 bytes, hidden): ", email)
		value, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()

		if err != nil {
			return fmt.Errorf("input unavailable")
		}

		if len(value) < 12 || len(value) > 72 {
			return fmt.Errorf("training password length invalid")
		}

		hash, err := bcrypt.GenerateFromPassword(value, bcrypt.DefaultCost)
		clear(value)
		if err != nil {
			return fmt.Errorf("hashing failed")
		}

		_, err = db.Exec(`INSERT INTO users(email, password_hash) VALUES($1,$2)
			ON CONFLICT(email) DO UPDATE SET password_hash=EXCLUDED.password_hash`,
			email, string(hash))
		if err != nil {
			return fmt.Errorf("seed failed")
		}
	}

	return nil
}

func GetUserByEmail(ctx context.Context, db *sql.DB, user User) (string, string, error) {
	var userId string
	var hash string

	err := db.QueryRowContext(ctx,
		"SELECT user_id, password_hash FROM users WHERE email = $1",
		user.Email).Scan(&userId, &hash)

	if errors.Is(err, sql.ErrNoRows) {
		return "", "", fmt.Errorf("empty response: %w", err)
	}
	if err != nil {
		return "", "", fmt.Errorf("query error: %w", err)
	}

	return userId, hash, nil
}

func main() {
	db, err := openDB()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if len(os.Args) > 1 && os.Args[1] == "seed" {
		if err := seed(db); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Training users prepared; no values printed.")
		return
	}

	app := &App{
		DB:           db,
		Sessions:     NewSessions(),
		LoginLimiter: NewLoginLimiter(5, time.Minute),
		UploadDir:    os.Getenv("UPLOAD_DIR"),
		Analyzer: &StubAnalyzer{
			Delay: time.Second,
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()

		if app.DB.PingContext(ctx) != nil {
			writeError(w, r, 503, "not_ready", "Database unavailable", "")
			return
		}

		writeJSON(w, 200, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("POST /api/v1/auth/login", app.login)
	mux.HandleFunc("GET /api/v1/me", app.me)
	mux.HandleFunc("POST /api/v1/auth/logout", app.logout)
	mux.HandleFunc("POST /api/v1/resumes", app.uploadResume)
	mux.HandleFunc("GET /api/v1/resumes/{resume_id}", app.getResume)
	mux.HandleFunc("POST /api/v1/resumes/{resume_id}/parse", app.parseResume)
	mux.HandleFunc("GET /api/v1/resumes/{resume_id}/file", app.downloadResume)
	mux.HandleFunc("DELETE /api/v1/resumes/{resume_id}", app.deleteResume)
	mux.HandleFunc("POST /api/v1/analyses", app.startAnalysis)
	mux.HandleFunc("GET /api/v1/analyses/{job_id}", app.getAnalysisStatus)

	server := &http.Server{
		Addr:              ":8080",
		Handler:           withRequestID(withRoutingErrors(mux)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)

	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		app.runResumeCleanup(ctx)
	}()

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		app.runAnalysisWorker(ctx)
	}()

	defer func() {
		stop()
		<-workerDone
		<-cleanupDone
	}()

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("HTTP server starting on %s", server.Addr)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server failed: %v", err)
		}
		return

	case <-ctx.Done():
		log.Print("Shutting down HTTP server...")
	}

	stop()

	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		8*time.Second,
	)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown failed: %v", err)

		if closeErr := server.Close(); closeErr != nil {
			log.Printf("HTTP server close failed: %v", closeErr)
		}
	}

	if err := <-serverErr; !errors.Is(err, http.ErrServerClosed) {
		log.Printf("HTTP server stopped with error: %v", err)
	}

	log.Print("HTTP server stopped")
}
