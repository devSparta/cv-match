BEGIN;

CREATE TABLE IF NOT EXISTS analysis_jobs (
    job_id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(user_id),
    resume_id bigint NOT NULL
    REFERENCES resumes(resume_id) ON DELETE CASCADE,

    vacancy_text text NOT NULL
    CHECK (char_length(vacancy_text) BETWEEN 1 AND 20000)
    CHECK (char_length(btrim(vacancy_text)) > 0),

    vacancy_hash text NOT NULL,

    status text NOT NULL DEFAULT 'queued'
    CHECK (status IN ('queued', 'running', 'done', 'failed')),

    result jsonb,
    score_source text,
    error_code text,
    error_message text,
    error_field text,
    request_id text NOT NULL,

    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,

    CONSTRAINT analysis_jobs_request_unique
    UNIQUE (user_id, resume_id, vacancy_hash)
    );

CREATE INDEX IF NOT EXISTS analysis_jobs_queue
    ON analysis_jobs (status, created_at, job_id);

CREATE INDEX IF NOT EXISTS analysis_jobs_resume
    ON analysis_jobs (resume_id);

COMMIT;