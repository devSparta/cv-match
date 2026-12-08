package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"
)

const resumeCleanupInterval = time.Minute
const resumeCleanupTimeout = 30 * time.Second

func (app *App) cleanupExpiredResumes(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	query := `SELECT resume_id, storage_name
		FROM resumes
		WHERE expires_at <= now()
		ORDER BY expires_at, resume_id
		LIMIT 100`

	rows, err := app.DB.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("select expired resumes: %w", err)
	}

	type expiredResume struct {
		id          int64
		storageName string
	}
	var resumes []expiredResume

	for rows.Next() {
		var resume expiredResume
		if err = rows.Scan(&resume.id, &resume.storageName); err != nil {
			rows.Close()
			return fmt.Errorf("scan expired resume: %w", err)
		}
		resumes = append(resumes, resume)
	}

	readErr := rows.Err()
	closeErr := rows.Close()
	if readErr != nil {
		return fmt.Errorf("read expired resumes: %w", readErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close expired resumes: %w", closeErr)
	}

	query = `DELETE FROM resumes
		WHERE resume_id = $1 AND expires_at <= now()`

	var cleanupErrors []error
	for _, resume := range resumes {
		if err = ctx.Err(); err != nil {
			return errors.Join(append(cleanupErrors, err)...)
		}

		if err = os.Remove(resume.storageName); err != nil &&
			!errors.Is(err, os.ErrNotExist) {
			cleanupErrors = append(cleanupErrors,
				fmt.Errorf("remove resume %d: %w", resume.id, err))
			continue
		}

		if _, err = app.DB.ExecContext(ctx, query, resume.id); err != nil {
			cleanupErrors = append(cleanupErrors,
				fmt.Errorf("delete resume %d: %w", resume.id, err))
		}
	}

	return errors.Join(cleanupErrors...)
}

func (app *App) RunResumeCleanup(ctx context.Context) {
	ticker := time.NewTicker(resumeCleanupInterval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}

		cleanupCtx, cancel := context.WithTimeout(ctx, resumeCleanupTimeout)
		err := app.cleanupExpiredResumes(cleanupCtx)
		cancel()

		if err != nil && ctx.Err() == nil {
			log.Printf("resume cleanup: %v", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
