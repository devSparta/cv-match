package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"edu.local/backend/internal/analysis"
	"edu.local/backend/internal/auth"
	"edu.local/backend/internal/database"
	"edu.local/backend/internal/document"
	"edu.local/backend/internal/httpapi"
)

func Run() {
	db, err := database.Open()
	if err != nil {
		log.Fatal(err)
	}

	defer db.Close()

	if len(os.Args) > 1 && os.Args[1] == "seed" {
		if err := database.Seed(db); err != nil {
			log.Fatal(err)
		}

		fmt.Println("Training users prepared; no values printed.")
		return
	}

	scoreSource := os.Getenv("SCORE_SOURCE")
	if scoreSource == "" {
		scoreSource = "score-local-v1"
	}

	analyzer, err := analysis.NewHTTPAnalyzer(os.Getenv("DS_BASE_URL"), os.Getenv("DS_TIMEOUT"), scoreSource)
	if err != nil {
		log.Fatal(err)
	}

	app := &httpapi.App{
		DB:           db,
		Sessions:     auth.NewSessions(time.Now),
		LoginLimiter: auth.NewLoginLimiter(5, time.Minute),
		UploadDir:    os.Getenv("UPLOAD_DIR"),
		Extractor:    document.NewExtractor(),
		Analysis: &analysis.Service{
			DB:       db,
			Analyzer: analyzer,
		},
		CORSOrigins: strings.TrimSpace(os.Getenv("CORS_ORIGINS")),
	}

	server := &http.Server{
		Addr:              ":8080",
		Handler:           app.Routes(),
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
		app.RunResumeCleanup(ctx)
	}()

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		app.Analysis.Run(ctx)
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
