CREATE TABLE IF NOT EXISTS ai_triage_knowledge_queries (
    query_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    query_text VARCHAR(120) NOT NULL,
    category VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin,
    result_count INT NOT NULL,
    matched BOOLEAN NOT NULL,
    created_at_ms BIGINT NOT NULL,
    demo BOOLEAN NOT NULL DEFAULT FALSE,
    INDEX ai_triage_knowledge_queries_time (created_at_ms, query_id)
) DEFAULT CHARACTER SET utf8mb4;
