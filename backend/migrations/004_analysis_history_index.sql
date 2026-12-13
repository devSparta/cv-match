BEGIN;

CREATE INDEX IF NOT EXISTS analysis_jobs_owner_history
    ON analysis_jobs (user_id, created_at DESC, job_id DESC)
    WHERE status = 'done';

COMMIT;
