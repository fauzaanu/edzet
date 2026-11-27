CREATE TABLE ai_usage (
    id TEXT PRIMARY KEY,
    harness TEXT NOT NULL CHECK (length(harness) > 0),
    model TEXT NOT NULL,
    prompt_chars INTEGER NOT NULL CHECK (prompt_chars >= 0),
    output_chars INTEGER NOT NULL DEFAULT 0 CHECK (output_chars >= 0),
    status TEXT NOT NULL CHECK (status IN ('queued', 'done', 'failed', 'cancelled')),
    created_at TEXT NOT NULL
);

CREATE INDEX ai_usage_created_at ON ai_usage(created_at);
