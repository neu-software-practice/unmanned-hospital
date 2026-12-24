CREATE TABLE IF NOT EXISTS ai_triage_knowledge_articles (
    article_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    latest_version INT NOT NULL,
    published_version INT,
    demo BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (article_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_knowledge_versions (
    article_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    version_no INT NOT NULL,
    status VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    category VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    question VARCHAR(200) NOT NULL,
    answer TEXT NOT NULL,
    campus VARCHAR(100),
    exam_name VARCHAR(100),
    source_title VARCHAR(200) NOT NULL,
    source_url VARCHAR(500),
    source_note TEXT,
    navigation_location_id VARCHAR(100),
    updated_at_ms BIGINT NOT NULL,
    updated_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    reviewed_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    review_note VARCHAR(500),
    PRIMARY KEY (article_id, version_no),
    FOREIGN KEY (article_id) REFERENCES ai_triage_knowledge_articles (article_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_knowledge_feedback (
    article_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    version_no INT NOT NULL,
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    helpful BOOLEAN NOT NULL,
    reason VARCHAR(500),
    updated_at_ms BIGINT NOT NULL,
    PRIMARY KEY (article_id, version_no, patient_id),
    FOREIGN KEY (article_id, version_no) REFERENCES ai_triage_knowledge_versions (article_id, version_no)
) DEFAULT CHARACTER SET utf8mb4;
