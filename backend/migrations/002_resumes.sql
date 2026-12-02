BEGIN;

CREATE TABLE IF NOT EXISTS resumes (
                         resume_id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
                         user_id bigint NOT NULL REFERENCES users(user_id),
                         storage_name text NOT NULL UNIQUE,
                         status text NOT NULL DEFAULT 'accepted'
                             CHECK (status IN ('accepted', 'parsed', 'rejected')),
                         extracted_text text,
                         rejection_reason text,
                         created_at timestamptz NOT NULL DEFAULT now(),
                         expires_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS resumes_owner ON resumes(user_id);
CREATE INDEX IF NOT EXISTS resumes_expiration ON resumes(expires_at);

COMMIT;